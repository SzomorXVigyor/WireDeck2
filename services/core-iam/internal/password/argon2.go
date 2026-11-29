package password

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	argonTime           uint32 = 2
	argonMemory         uint32 = 64 * 1024 // 64 MiB
	argonThreads        uint8  = 1
	argonKeyLen         uint32 = 32
	saltLen                    = 16
	maxConcurrentHashes        = 4 // caps peak Argon2id RAM at ~256 MiB
	hashQueueTimeout           = 3 * time.Second
)

// ErrBusy is returned when all Argon2id concurrency slots remain saturated past hashQueueTimeout.
var ErrBusy = errors.New("authentication service busy, please retry")

var hashSem = make(chan struct{}, maxConcurrentHashes)

// Precomputed valid PHC Argon2id hash with identical parameters (m=65536,t=2,p=1)
// used for constant-work dummy verification on unknown/inactive accounts.
const dummyPHCHash = "$argon2id$v=19$m=65536,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func acquireSlot(ctx context.Context) error {
	timer := time.NewTimer(hashQueueTimeout)
	defer timer.Stop()
	select {
	case hashSem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ErrBusy
	case <-timer.C:
		return ErrBusy
	}
}

func releaseSlot() {
	<-hashSem
}

// Hash encodes a plaintext password using Argon2id in standard PHC string format.
func Hash(plain string) (string, error) {
	return HashContext(context.Background(), plain)
}

// HashContext encodes plain with Argon2id bounded by the global concurrency semaphore.
func HashContext(ctx context.Context, plain string) (string, error) {
	if len(plain) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	if err := acquireSlot(ctx); err != nil {
		return "", err
	}
	defer releaseSlot()

	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	hash := argon2.IDKey([]byte(plain), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonTime,
		argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// Verify checks plain against a PHC-formatted Argon2id hash in constant time.
func Verify(plain, encoded string) bool {
	ok, err := VerifyContext(context.Background(), plain, encoded)
	return err == nil && ok
}

// VerifyContext checks plain against encoded under the global Argon2id concurrency semaphore.
func VerifyContext(ctx context.Context, plain, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, nil
	}
	var memory, iterations uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &threads); err != nil {
		return false, nil
	}
	if memory == 0 || memory > 256*1024 || iterations == 0 || iterations > 10 || threads == 0 || threads > 4 {
		return false, nil
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, nil
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) == 0 || len(expected) > 64 {
		return false, nil
	}
	if err := acquireSlot(ctx); err != nil {
		return false, err
	}
	defer releaseSlot()

	actual := argon2.IDKey([]byte(plain), salt, iterations, memory, threads, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

// DummyVerifyContext performs an identical-cost Argon2id verification against a static hash
// through the global concurrency semaphore to mitigate login timing enumeration.
func DummyVerifyContext(ctx context.Context, plain string) error {
	_, err := VerifyContext(ctx, plain, dummyPHCHash)
	return err
}
