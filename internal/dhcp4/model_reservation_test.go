package dhcp4_test

import (
	"testing"

	"github.com/wfdewith/terraform-provider-kea/internal/dhcp4"
)

func TestParseReservationID(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    int64
		wantErr bool
	}{
		{"global", "0/hw-address/02:b5:00:00:00:01", 0, false},
		{"above int32", "2147483648/hw-address/02:b5:00:00:00:01", 2147483648, false},
		{"max uint32", "4294967295/hw-address/02:b5:00:00:00:01", 4294967295, false},
		{"above uint32", "4294967296/hw-address/02:b5:00:00:00:01", 0, true},
		{"negative", "-1/hw-address/02:b5:00:00:00:01", 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, d := dhcp4.ParseReservationID(tt.input)

			if (d != nil) != tt.wantErr {
				t.Errorf("ParseReservationID(%q) error = %v, wantErr %v", tt.input, d, tt.wantErr)
				return
			}

			if !tt.wantErr {
				if got["subnet_id"] != tt.want {
					t.Errorf("ParseReservationID(%q) subnet_id = %v, want %v", tt.input, got["subnet_id"], tt.want)
				}
			}
		})
	}
}
