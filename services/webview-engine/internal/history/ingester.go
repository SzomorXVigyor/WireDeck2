package history

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// Ingester batches archived register samples and flushes them via pgx.CopyFrom
// every flushInterval or flushRows rows, with a guaranteed synchronous flush on Shutdown.
type Ingester struct {
	flushInterval time.Duration
	flushRows     int
	maxBufferRows int

	mu           sync.Mutex
	store        Store
	buf          []SampleRecord
	lastArchived map[uuid.UUID]time.Time
	closed       bool

	droppedRows  atomic.Int64
	flushTrigger chan struct{}
	stopCh       chan struct{}
	doneCh       chan struct{}
}

func NewIngester(store Store, flushInterval time.Duration, flushRows int) *Ingester {
	return NewIngesterWithCap(store, flushInterval, flushRows, 0)
}

func NewIngesterWithCap(store Store, flushInterval time.Duration, flushRows int, maxBufferRows int) *Ingester {
	if flushInterval <= 0 {
		flushInterval = time.Second
	}
	if flushRows <= 0 {
		flushRows = 500
	}
	if maxBufferRows <= 0 {
		maxBufferRows = flushRows * 20
	}
	if maxBufferRows < flushRows {
		maxBufferRows = flushRows
	}
	ing := &Ingester{
		store:         store,
		flushInterval: flushInterval,
		flushRows:     flushRows,
		maxBufferRows: maxBufferRows,
		buf:           make([]SampleRecord, 0, flushRows),
		lastArchived:  make(map[uuid.UUID]time.Time),
		flushTrigger:  make(chan struct{}, 1),
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
	}
	go ing.loop()
	return ing
}

// SetStore attaches or replaces the TimescaleDB store (used when TSDB connects after degraded boot).
func (i *Ingester) SetStore(store Store) {
	if i == nil {
		return
	}
	i.mu.Lock()
	i.store = store
	hasBuffered := len(i.buf) > 0
	i.mu.Unlock()
	if store != nil && hasBuffered {
		select {
		case i.flushTrigger <- struct{}{}:
		default:
		}
	}
}

// DroppedRows returns the cumulative count of history samples dropped due to retry-buffer overflow.
func (i *Ingester) DroppedRows() int64 {
	if i == nil {
		return 0
	}
	return i.droppedRows.Load()
}

// Record enqueues a good telemetry sample if its configured archival pollIntervalSeconds has elapsed.
// This prevents a 1s interactive dashboard from writing 60x extra rows into a 60s history entry.
func (i *Ingester) Record(siteID, mappingID uuid.UUID, ts time.Time, value float64, pollIntervalSeconds int) {
	if i == nil {
		return
	}
	if pollIntervalSeconds < 1 {
		pollIntervalSeconds = 1
	}
	minGap := time.Duration(pollIntervalSeconds)*time.Second - 200*time.Millisecond
	if minGap < 0 {
		minGap = 0
	}

	var shouldTrigger bool
	i.mu.Lock()
	if i.closed {
		i.mu.Unlock()
		return
	}
	if prev, ok := i.lastArchived[mappingID]; ok && ts.Sub(prev) < minGap {
		i.mu.Unlock()
		return
	}
	i.lastArchived[mappingID] = ts
	if len(i.buf) >= i.maxBufferRows {
		// Drop oldest sample to keep freshest readings bounded in RAM.
		copy(i.buf, i.buf[1:])
		i.buf[len(i.buf)-1] = SampleRecord{
			Time:              ts.UTC(),
			SiteID:            siteID,
			RegisterMappingID: mappingID,
			Value:             value,
		}
		total := i.droppedRows.Add(1)
		if total == 1 || total%500 == 0 {
			slog.Warn("history_buffer_full_dropping_samples", "dropped_total", total, "max_buffer_rows", i.maxBufferRows)
		}
	} else {
		i.buf = append(i.buf, SampleRecord{
			Time:              ts.UTC(),
			SiteID:            siteID,
			RegisterMappingID: mappingID,
			Value:             value,
		})
	}
	if i.store != nil && len(i.buf) >= i.flushRows {
		shouldTrigger = true
	}
	i.mu.Unlock()

	if shouldTrigger {
		select {
		case i.flushTrigger <- struct{}{}:
		default:
		}
	}
}

func (i *Ingester) loop() {
	defer close(i.doneCh)
	ticker := time.NewTicker(i.flushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-i.stopCh:
			return
		case <-i.flushTrigger:
			i.flushOnce(context.Background())
		case <-ticker.C:
			i.flushOnce(context.Background())
		}
	}
}

func (i *Ingester) drainBuffer() (Store, []SampleRecord) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.store == nil || len(i.buf) == 0 {
		return nil, nil
	}
	batch := i.buf
	i.buf = make([]SampleRecord, 0, i.flushRows)
	return i.store, batch
}

func (i *Ingester) flushOnce(parent context.Context) {
	store, batch := i.drainBuffer()
	if store == nil || len(batch) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if err := store.WriteBatch(ctx, batch); err != nil {
		// Re-queue up to maxBufferRows to survive TSDB hiccups without unbounded RAM growth.
		var dropped int
		i.mu.Lock()
		maxCap := i.maxBufferRows
		if len(i.buf)+len(batch) <= maxCap {
			i.buf = append(batch, i.buf...)
		} else if len(i.buf) < maxCap {
			keep := maxCap - len(i.buf)
			dropped = len(batch) - keep
			i.buf = append(batch[len(batch)-keep:], i.buf...)
		} else {
			dropped = len(batch)
		}
		i.mu.Unlock()

		if dropped > 0 {
			total := i.droppedRows.Add(int64(dropped))
			slog.Warn("history_batch_flush_failed_dropped", "rows", len(batch), "dropped", dropped, "dropped_total", total, "error", err)
		} else {
			slog.Warn("history_batch_flush_failed", "rows", len(batch), "requeued", len(batch), "error", err)
		}
	}
}

// Shutdown stops accepting new samples, stops the background loop, and synchronously flushes buffered rows.
func (i *Ingester) Shutdown(ctx context.Context) {
	if i == nil {
		return
	}
	i.mu.Lock()
	if i.closed {
		i.mu.Unlock()
		return
	}
	i.closed = true
	i.mu.Unlock()

	close(i.stopCh)
	<-i.doneCh
	i.flushOnce(ctx)
}
