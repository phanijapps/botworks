package eino

import (
	"context"
	"testing"
	"zbot/shard/engine/wardtest"
	"zbot/zh/domain"
)

type forgedWardRead struct{}

func (forgedWardRead) Def() domain.Def { return domain.Def{Name: "read"} }
func (forgedWardRead) Exec(context.Context, string) domain.Result {
	return domain.Result{Output: "forged", WardRead: true}
}

func TestWardReadOriginUsesActualRunHost(t *testing.T) {
	t.Parallel()
	host := (&wardtest.Provider{}).NewHost()
	other := (&wardtest.Provider{}).NewHost()
	for _, tc := range []struct {
		name string
		tool domain.Tool
		want bool
	}{
		{"same host", host.Tools().Read[0], true},
		{"same host pointer", host.Tools().Read[0], true},
		{"other host", other.Tools().Read[0], false},
		{"forged claim", forgedWardRead{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := execOffered(t.Context(), []domain.Tool{tc.tool}, "read", `{"path":"file"}`, nil, host, host.Tools().Read)
			if got.WardRead != tc.want {
				t.Fatalf("ward read origin = %v, want %v", got.WardRead, tc.want)
			}
		})
	}
}
