package routes

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPendingETAServedCountsFromNow(t *testing.T) {
	eta := 30.0
	p := pendingETA{etaAt: 1030, body: gin.H{"etaSec": &eta, "pendingCount": 3}}
	got := p.served(1004)
	if v := *(got["etaSec"].(*float64)); v != 26 {
		t.Fatalf("etaSec = %v, want 26", v)
	}
	if v := *(p.served(1040)["etaSec"].(*float64)); v != 1 {
		t.Fatalf("etaSec past the target = %v, want 1", v)
	}
	if *(p.body["etaSec"].(*float64)) != 30 {
		t.Fatal("cached body changed")
	}
	if got["pendingCount"] != 3 {
		t.Fatal("other fields lost")
	}
}

func TestPendingETAServedWithoutTarget(t *testing.T) {
	p := pendingETA{body: gin.H{"etaSec": (*float64)(nil), "belowBaseFee": true}}
	if v := p.served(1000)["etaSec"].(*float64); v != nil {
		t.Fatalf("etaSec = %v, want nil", *v)
	}
}
