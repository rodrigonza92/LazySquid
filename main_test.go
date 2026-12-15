package main

import (
	"errors"
	"testing"

	"github.com/rodrigonza92/LazySquid/internal/ssh"
)

// rootRequired must gate root on the launch mode: localhost mode (no
// servers.yaml) and config errors require root; valid remote configs run
// unprivileged.
func TestRootRequired(t *testing.T) {
	tests := []struct {
		name    string
		servers []ssh.ServerConfig
		cfgErr  error
		want    bool
	}{
		{
			name:    "no servers.yaml means localhost mode (root required)",
			servers: nil,
			cfgErr:  nil,
			want:    true,
		},
		{
			name:    "empty servers list means localhost mode (root required)",
			servers: []ssh.ServerConfig{},
			cfgErr:  nil,
			want:    true,
		},
		{
			name:    "invalid servers.yaml is conservative (root required)",
			servers: nil,
			cfgErr:  errors.New("invalid acl_path"),
			want:    true,
		},
		{
			name: "valid remote servers run unprivileged",
			servers: []ssh.ServerConfig{
				{Name: "production-lima", Host: "192.168.1.100", Port: 22, User: "admin"},
			},
			cfgErr: nil,
			want:   false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rootRequired(tt.servers, tt.cfgErr); got != tt.want {
				t.Errorf("rootRequired(%v, %v) = %v, want %v", tt.servers, tt.cfgErr, got, tt.want)
			}
		})
	}
}
