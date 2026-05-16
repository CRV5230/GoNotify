package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

var ErrUnsafeTargetURL = errors.New("unsafe target_url")

type HostResolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

type TargetPolicyConfig struct {
	AllowPrivateTargets bool
	Resolver            HostResolver
}

type TargetPolicy struct {
	allowPrivateTargets bool
	resolver            HostResolver
	dialer              net.Dialer
}

func NewTargetPolicy(cfg TargetPolicyConfig) TargetPolicy {
	resolver := cfg.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	return TargetPolicy{
		allowPrivateTargets: cfg.AllowPrivateTargets,
		resolver:            resolver,
	}
}

func (p TargetPolicy) ValidateCreationTarget(raw string) error {
	parsed, err := parseWebhookURL(raw)
	if err != nil {
		return ErrInvalidTargetURL
	}
	if p.allowPrivateTargets {
		return nil
	}
	if err := rejectHost(parsed.Hostname()); err != nil {
		return err
	}
	return nil
}

func (p TargetPolicy) ValidateDispatchTarget(ctx context.Context, raw string) error {
	parsed, err := parseWebhookURL(raw)
	if err != nil {
		return ErrInvalidTargetURL
	}
	if p.allowPrivateTargets {
		return nil
	}
	host := parsed.Hostname()
	if err := rejectHost(host); err != nil {
		return err
	}
	if parsedIP, err := netip.ParseAddr(host); err == nil {
		if isUnsafeAddr(parsedIP) {
			return ErrUnsafeTargetURL
		}
		return nil
	}
	ips, err := p.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return fmt.Errorf("%w: resolve host: %v", ErrUnsafeTargetURL, err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("%w: host has no ip", ErrUnsafeTargetURL)
	}
	for _, ip := range ips {
		addr, ok := netip.AddrFromSlice(ip.IP)
		if !ok {
			return fmt.Errorf("%w: invalid resolved ip", ErrUnsafeTargetURL)
		}
		if isUnsafeAddr(addr.Unmap()) {
			return fmt.Errorf("%w: resolved private or reserved address", ErrUnsafeTargetURL)
		}
	}
	return nil
}

func (p TargetPolicy) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if p.allowPrivateTargets {
		return p.dialer.DialContext(ctx, network, address)
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid dial address: %v", ErrUnsafeTargetURL, err)
	}
	if err := rejectHost(host); err != nil {
		return nil, err
	}
	if parsedIP, err := netip.ParseAddr(host); err == nil {
		addr := parsedIP.Unmap()
		if isUnsafeAddr(addr) {
			return nil, ErrUnsafeTargetURL
		}
		return p.dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
	}
	ips, err := p.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("%w: resolve host: %v", ErrUnsafeTargetURL, err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("%w: host has no ip", ErrUnsafeTargetURL)
	}
	var lastErr error
	for _, ip := range ips {
		addr, ok := netip.AddrFromSlice(ip.IP)
		if !ok {
			return nil, fmt.Errorf("%w: invalid resolved ip", ErrUnsafeTargetURL)
		}
		addr = addr.Unmap()
		if isUnsafeAddr(addr) {
			return nil, fmt.Errorf("%w: resolved private or reserved address", ErrUnsafeTargetURL)
		}
		conn, err := p.dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func parseWebhookURL(raw string) (*url.URL, error) {
	parsed, err := url.ParseRequestURI(raw)
	if err != nil {
		return nil, err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, ErrInvalidTargetURL
	}
	if parsed.Hostname() == "" || parsed.User != nil {
		return nil, ErrInvalidTargetURL
	}
	return parsed, nil
}

func rejectHost(host string) error {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "" || host == "localhost" {
		return ErrUnsafeTargetURL
	}
	if parsedIP, err := netip.ParseAddr(host); err == nil && isUnsafeAddr(parsedIP.Unmap()) {
		return ErrUnsafeTargetURL
	}
	return nil
}

func isUnsafeAddr(addr netip.Addr) bool {
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalMulticast() || addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified()
}
