package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// A site with no known LAN subnets must not accept device hosts at all (no DB is touched before the check).
func TestCreateDeviceRejectsHostWhenNoSubnets(t *testing.T) {
	s := &Service{}
	for _, subnets := range [][]string{nil, {"10.1.0.0/24"}} {
		_, err := s.CreateDevice(context.Background(), CreateDeviceInput{SiteID: uuid.New(), Name: "PLC", Host: "8.8.8.8", Port: 502, LanSubnets: subnets})
		if !errors.Is(err, ErrHostOutOfSubnets) {
			t.Fatalf("subnets %v: got %v, want ErrHostOutOfSubnets", subnets, err)
		}
	}
}
