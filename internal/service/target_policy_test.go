package service

import (
	"context"
	"net"
	"testing"
)

type stubResolver struct {
	ips []net.IPAddr
	err error
}

func (s stubResolver) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	return s.ips, s.err
}

func TestTargetPolicyRejectsUnsafeCreationTargets(t *testing.T) {
	policy := NewTargetPolicy(TargetPolicyConfig{})
	for _, raw := range []string{
		"http://127.0.0.1:8080/callback",
		"http://localhost:8080/callback",
		"http://192.168.1.10/callback",
		"ftp://example.com/callback",
	} {
		if err := policy.ValidateCreationTarget(raw); err == nil {
			t.Fatalf("expected unsafe creation target rejection for %s", raw)
		}
	}
	if err := policy.ValidateCreationTarget("https://example.com/callback"); err != nil {
		t.Fatalf("expected public target allowed, got %v", err)
	}
}

func TestTargetPolicyRejectsPrivateResolvedDispatchTarget(t *testing.T) {
	policy := NewTargetPolicy(TargetPolicyConfig{
		Resolver: stubResolver{ips: []net.IPAddr{{IP: net.ParseIP("10.0.0.5")}}},
	})
	if err := policy.ValidateDispatchTarget(context.Background(), "https://example.com/callback"); err == nil {
		t.Fatal("expected dispatch target to reject resolved private address")
	}
}

func TestTargetPolicyAllowsPrivateTargetsWhenEnabled(t *testing.T) {
	policy := NewTargetPolicy(TargetPolicyConfig{
		AllowPrivateTargets: true,
		Resolver:            stubResolver{ips: []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}},
	})
	if err := policy.ValidateCreationTarget("http://127.0.0.1:8080/callback"); err != nil {
		t.Fatalf("expected private target allowed in opt-in mode, got %v", err)
	}
	if err := policy.ValidateDispatchTarget(context.Background(), "http://127.0.0.1:8080/callback"); err != nil {
		t.Fatalf("expected private dispatch target allowed in opt-in mode, got %v", err)
	}
}

func TestTargetPolicyDialContextRejectsResolvedPrivateIP(t *testing.T) {
	policy := NewTargetPolicy(TargetPolicyConfig{
		Resolver: stubResolver{ips: []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}},
	})
	conn, err := policy.DialContext(context.Background(), "tcp", "example.com:80")
	if err == nil {
		if conn != nil {
			_ = conn.Close()
		}
		t.Fatal("expected dial-time private resolved address rejection")
	}
}
