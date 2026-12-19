package wireguard

import "testing"

func TestIsMikroTikManagementPort(t *testing.T) {
	blocked := []int{21, 22, 23, 80, 443, 8291, 8728, 8729}
	for _, p := range blocked {
		if !IsMikroTikManagementPort(p) {
			t.Errorf("expected MikroTik management port %d to be blocked", p)
		}
	}

	allowed := []int{502, 503, 5900, 5901, 8080, 1883}
	for _, p := range allowed {
		if IsMikroTikManagementPort(p) {
			t.Errorf("expected non-management port %d to be allowed", p)
		}
	}

	d1 := DefaultDeniedPorts()
	if len(d1) != len(blocked) {
		t.Fatalf("expected %d denied ports, got %d", len(blocked), len(d1))
	}
	d1[0] = 9999
	d2 := DefaultDeniedPorts()
	if d2[0] == 9999 {
		t.Fatal("DefaultDeniedPorts must return a defensive copy")
	}
}
