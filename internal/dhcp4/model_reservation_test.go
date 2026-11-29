package dhcp4_test

import (
	"bytes"
	"net"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/wfdewith/terraform-provider-kea/internal/dhcp4"
	"github.com/wfdewith/terraform-provider-kea/kea"
)

func TestBuildQueryHWAddress(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"colons", "02:b5:00:00:00:01"},
		{"colons uppercase", "02:B5:00:00:00:01"},
		{"dashes", "02-b5-00-00-00-01"},
		{"dots", "02b5.0000.0001"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want, err := net.ParseMAC(tt.input)
			if err != nil {
				t.Fatalf("net.ParseMAC(%q) error = %v", tt.input, err)
			}

			m := dhcp4.ReservationModel{
				SubnetID:  types.Int64Value(1),
				HWAddress: hwtypes.NewMACAddressValue(tt.input),
			}

			idType, id, ok := m.BuildQuery().Identifier()
			if !ok || idType != "hw-address" {
				t.Errorf("BuildQuery() identifier type = %q, ok = %v, want \"hw-address\"", idType, ok)
				return
			}

			// ParseByteString mirrors how Kea decodes the identifier.
			got, err := kea.ParseByteString(id)
			if err != nil {
				t.Errorf("BuildQuery() identifier %q is not decodable by Kea: %v", id, err)
				return
			}

			if !bytes.Equal(got, want) {
				t.Errorf("BuildQuery() identifier = %x, want %x", got, want)
			}
		})
	}
}

func TestParseReservationID(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    int64
		wantErr bool
	}{
		{"global", "0/hw-address/02:b5:00:00:00:01", 0, false},
		{"above int32", "2147483648/hw-address/02:b5:00:00:00:01", 2147483648, false},
		{"max subnet id", "4294967294/hw-address/02:b5:00:00:00:01", 4294967294, false},
		{"unused subnet id", "4294967295/hw-address/02:b5:00:00:00:01", 0, true},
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
