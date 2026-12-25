package keadhcp4

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"testing"

	"github.com/wfdewith/terraform-provider-kea/kea"
)

func TestMergeSubnet(t *testing.T) {
	const current = `{
		"id": 1, "subnet": "192.0.2.0/24",
		"authoritative": true, "allocator": "random", "t1-percent": 0.4,
		"boot-file-name": "old", "valid-lifetime": 3600,
		"option-data": [
			{"code": 15, "name": "domain-name", "space": "dhcp4", "data": "a", "csv-format": true, "client-classes": ["A"], "user-context": {"n": 1}},
			{"code": 15, "name": "domain-name", "space": "dhcp4", "data": "b", "csv-format": true, "client-classes": ["B"], "user-context": {"n": 2}}
		],
		"pools": [
			{"pool": "192.0.2.10-192.0.2.20", "pool-id": 1, "option-data": [{"code": 3, "space": "dhcp4", "data": "192.0.2.1", "csv-format": true, "user-context": {"n": 3}}]},
			{"pool": "192.0.2.64/26", "pool-id": 2, "client-classes": ["C"]}
		]
	}`
	domainName := func(data, class string) OptionData {
		return OptionData{Name: new("domain-name"), Value: kea.CSVString(data), ClientClasses: []string{class}}
	}

	tests := []struct {
		name string
		want Subnet
		json string
	}{
		{
			name: "unset modelled settings are removed",
			want: Subnet{},
			json: `{"authoritative": true, "allocator": "random", "t1-percent": 0.4}`,
		},
		{
			name: "modelled settings are replaced",
			want: Subnet{BootFileName: new("new"), ValidLifetime: new(uint32(60))},
			json: `{"authoritative": true, "allocator": "random", "t1-percent": 0.4, "boot-file-name": "new", "valid-lifetime": 60}`,
		},
		{
			name: "options follow their code and classes",
			want: Subnet{OptionData: []OptionData{domainName("c", "B"), domainName("d", "A"), {Code: new(uint8(6)), Value: kea.CSVString("192.0.2.53")}}},
			json: `{"authoritative": true, "allocator": "random", "t1-percent": 0.4, "option-data": [
				{"name": "domain-name", "data": "c", "csv-format": true, "client-classes": ["B"], "user-context": {"n": 2}},
				{"name": "domain-name", "data": "d", "csv-format": true, "client-classes": ["A"], "user-context": {"n": 1}},
				{"code": 6, "data": "192.0.2.53", "csv-format": true}
			]}`,
		},
		{
			name: "pools follow their range",
			want: Subnet{Pools: []Pool{
				{Pool: "192.0.2.30 - 192.0.2.40"},
				{Pool: "192.0.2.64 - 192.0.2.127"},
				{Pool: "192.0.2.10 - 192.0.2.25", OptionData: []OptionData{{Code: new(uint8(3)), Value: kea.CSVString("192.0.2.2")}}},
			}},
			json: `{"authoritative": true, "allocator": "random", "t1-percent": 0.4, "pools": [
				{"pool": "192.0.2.30 - 192.0.2.40"},
				{"pool": "192.0.2.64 - 192.0.2.127", "pool-id": 2},
				{"pool": "192.0.2.10 - 192.0.2.25", "pool-id": 1, "option-data": [{"code": 3, "data": "192.0.2.2", "csv-format": true, "user-context": {"n": 3}}]}
			]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.want.ID = 1
			tt.want.Subnet = netip.MustParsePrefix("192.0.2.0/24")

			merged, err := mergeSubnet(json.RawMessage(current), tt.want)
			if err != nil {
				t.Fatal(err)
			}

			var got, want map[string]any
			if err := json.Unmarshal(merged, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tt.json), &want); err != nil {
				t.Fatal(err)
			}
			want["id"], want["subnet"] = float64(1), "192.0.2.0/24"
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %v\nwant %v", got, want)
			}
		})
	}
}
