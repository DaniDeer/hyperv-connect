package transport

import (
	"testing"
	"time"
)

func TestTransportConstructorConfiguration(t *testing.T) {
	tests := []struct {
		name    string
		config  *Config
		wantErr bool
	}{
		{
			name:   "default configuration",
			config: NewConfig(),
		},
		{
			name: "custom timeout",
			config: &Config{
				ConnectTimeout: 30 * time.Second,
			},
		},
		{
			name:    "nil configuration",
			config:  nil,
			wantErr: true,
		},
		{
			name:    "zero timeout",
			config:  &Config{},
			wantErr: true,
		},
		{
			name: "negative timeout",
			config: &Config{
				ConnectTimeout: -time.Second,
			},
			wantErr: true,
		},
		{
			name: "excessive timeout",
			config: &Config{
				ConnectTimeout: 61 * time.Second,
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tcp, err := NewDirect(tt.config)

			if (err != nil) != tt.wantErr {
				t.Fatalf("TCP constructor error: %v", err)
			}

			if (tcp == nil) != tt.wantErr {
				t.Fatal("unexpected TCP transport instance")
			}

			udp, err := NewSimpleUDP(tt.config)

			if (err != nil) != tt.wantErr {
				t.Fatalf("UDP constructor error: %v", err)
			}

			if (udp == nil) != tt.wantErr {
				t.Fatal("unexpected UDP transport instance")
			}
		})
	}
}

func TestTimeoutBoundaryConditions(t *testing.T) {
	tests := []struct {
		timeout time.Duration
		valid   bool
	}{
		{0, false},
		{time.Nanosecond, true},
		{time.Microsecond, true},
		{time.Millisecond, true},
		{time.Second, true},
		{59 * time.Second, true},
		{60 * time.Second, true},
		{60*time.Second + time.Nanosecond, false},
		{61 * time.Second, false},
		{2 * time.Minute, false},
	}

	for _, tt := range tests {
		t.Run(tt.timeout.String(), func(t *testing.T) {
			config := &Config{
				ConnectTimeout: tt.timeout,
			}

			err := config.Validate()

			if (err == nil) != tt.valid {
				t.Fatalf(
					"timeout %v: expected valid=%v, got error=%v",
					tt.timeout,
					tt.valid,
					err,
				)
			}
		})
	}
}
