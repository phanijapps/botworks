package main

import "testing"

func TestResolveAddressPrecedence(t *testing.T) {
	cases := []struct {
		flag, env, want string
		wantErr         bool
	}{
		{"", "", defaultAddress, false},
		{"http://127.0.0.1:9000", "http://127.0.0.1:1", "http://127.0.0.1:9000", false}, // flag beats env
		{"", "http://127.0.0.1:9001", "http://127.0.0.1:9001", false},
		{"127.0.0.1:9002", "", "http://127.0.0.1:9002", false}, // scheme added
		{"localhost:9003/", "", "http://localhost:9003", false},
		{"  ", "", defaultAddress, false},
		{"::::", "", "", true},
		{"http://", "", "", true},
	}
	for _, c := range cases {
		got, err := resolveAddress(c.flag, c.env)
		if c.wantErr {
			if err == nil {
				t.Errorf("resolveAddress(%q,%q) = %q, want an error", c.flag, c.env, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("resolveAddress(%q,%q) = %q, %v; want %q", c.flag, c.env, got, err, c.want)
		}
	}
}

func TestIsUsageError(t *testing.T) {
	if !isUsageError(usageError{err: errNoAPI}) || !isUsageError(errString("unknown command \"x\" for \"zbot\"")) {
		t.Fatal("usage errors not recognized")
	}
	if isUsageError(errString("daemon unreachable at x")) {
		t.Fatal("a transport error is not a usage error")
	}
}

type errString string

func (e errString) Error() string { return string(e) }
