package history

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// With the TSDB unavailable the buffer stays bounded and keeps the newest readings.
func TestIngesterOverflowKeepsNewestBounded(t *testing.T) {
	ing := NewIngesterWithCap(nil, time.Hour, 10, 20)
	site := uuid.New()
	base := time.Now()
	var last uuid.UUID
	for n := 0; n < 1000; n++ {
		last = uuid.New()
		ing.Record(site, last, base.Add(time.Duration(n)*time.Millisecond), float64(n), 0)
	}
	ing.mu.Lock()
	defer ing.mu.Unlock()
	if len(ing.buf) > 20 {
		t.Fatalf("buffer grew to %d rows, cap is 20", len(ing.buf))
	}
	if got := ing.buf[len(ing.buf)-1]; got.RegisterMappingID != last || got.Value != 999 {
		t.Fatalf("newest sample not kept: %+v", got)
	}
	if ing.droppedRows.Load() != int64(1000-len(ing.buf)) {
		t.Fatalf("dropped %d, want %d", ing.droppedRows.Load(), 1000-len(ing.buf))
	}
}
