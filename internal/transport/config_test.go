package transport

import (
	"testing"
	"time"
)

func TestTransportConfigDefault(t *testing.T) {
	config := NewConfig()

	if config == nil {
		t.Fatal("NewConfig returned nil")
	}

	expectedTimeout := 5 * time.Second
	if config.ConnectTimeout != expectedTimeout {
		t.Errorf(
			"ConnectTimeout: got %v, want %v",
			config.ConnectTimeout,
			expectedTimeout,
		)
	}
}

func TestTransportConfigValidate(t *testing.T) {
	tests := []struct {
		name        string
		config      *Config
		wantErr     bool
		errContains string
	}{
		{
			name: "valid default config",
			config: &Config{
				ConnectTimeout: 5 * time.Second,
			},
			wantErr: false,
		},
		{
			name: "valid custom timeout",
			config: &Config{
				ConnectTimeout: 30 * time.Second,
			},
			wantErr: false,
		},
		{
			name: "max valid timeout",
			config: &Config{
				ConnectTimeout: 60 * time.Second,
			},
			wantErr: false,
		},
		{
			name: "zero timeout rejected",
			config: &Config{
				ConnectTimeout: 0,
			},
			wantErr:     true,
			errContains: "must be positive",
		},
		{
			name: "negative timeout rejected",
			config: &Config{
				ConnectTimeout: -1 * time.Second,
			},
			wantErr:     true,
			errContains: "must be positive",
		},
		{
			name: "timeout exceeds maximum",
			config: &Config{
				ConnectTimeout: 61 * time.Second,
			},
			wantErr:     true,
			errContains: "too long",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()

			if (err != nil) != tt.wantErr {
				t.Errorf(
					"Validate() error = %v, wantErr %v",
					err,
					tt.wantErr,
				)
				return
			}

			if tt.wantErr && err != nil {
				if tt.errContains != "" && !contains(err.Error(), tt.errContains) {
					t.Errorf(
						"error message: got %q, want to contain %q",
						err.Error(),
						tt.errContains,
					)
				}
			}
		})
	}
}

// contains checks if a string contains a substring (case-insensitive).
func contains(haystack, needle string) bool {
	for i := 0; i <= len(haystack)-len(needle); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
