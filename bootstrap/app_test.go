package bootstrap

import (
	"testing"

	"go.laravel.com/config"
)

func TestDefaultServerPort(t *testing.T) {
	opts := Options()

	tests := []struct {
		name string
		vars map[string]string
		want int
	}{
		{
			name: "defaults to 42080 when unset",
			vars: map[string]string{},
			want: 42080,
		},
		{
			name: "defaults to 42080 when blank",
			vars: map[string]string{"SERVER_PORT": ""},
			want: 42080,
		},
		{
			name: "respects explicit SERVER_PORT",
			vars: map[string]string{"SERVER_PORT": "9090"},
			want: 9090,
		},
		{
			name: "respects Laravel Cloud PORT",
			vars: map[string]string{"LARAVEL_CLOUD": "1", "PORT": "8080"},
			want: 8080,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := config.NewEnv(tc.vars)
			cfg := config.FromEnv(env)
			opts.Configure(cfg, env)

			if cfg.Server.Port != tc.want {
				t.Fatalf("cfg.Server.Port = %d, want %d", cfg.Server.Port, tc.want)
			}
		})
	}
}
