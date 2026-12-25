package dhcp4_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"reflect"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/wfdewith/terraform-provider-kea/internal/acctest"
	"github.com/wfdewith/terraform-provider-kea/kea"
	"github.com/wfdewith/terraform-provider-kea/kea/keadhcp4"
)

func TestAccSubnet_updateKeepsOtherSettings(t *testing.T) {
	acctest.PreCheckMemfile(t)

	const id = 130
	testAccMemfileCommand(t, "subnet4-add", fmt.Sprintf(`{"subnet4": [{
		"id": %d,
		"subnet": "10.67.30.0/24",
		"4o6-interface-id": "acc",
		"4o6-subnet": "2001:db8::/64",
		"allocator": "random",
		"authoritative": true,
		"cache-max-age": 500,
		"cache-threshold": 0.3,
		"calculate-tee-times": true,
		"ddns-conflict-resolution-mode": "no-check-with-dhcid",
		"ddns-ttl-percent": 0.4,
		"hostname-char-replacement": "x",
		"hostname-char-set": "[^A-Z]",
		"match-client-id": false,
		"max-valid-lifetime": 9000,
		"offer-lifetime": 77,
		"store-extended-info": true,
		"t1-percent": 0.4,
		"t2-percent": 0.8,
		"option-data": [{"name": "domain-name", "data": "acc.example", "user-context": {"option": 1}}],
		"pools": [{
			"pool": "10.67.30.10 - 10.67.30.20",
			"pool-id": 7,
			"ddns-send-updates": false,
			"hostname-char-set": "[^B]",
			"user-context": {"pool": 1}
		}]
	}]}`, id))

	config := func(bootFileName, lastAddress string) string {
		return acctest.ProviderConfigMemfile() + fmt.Sprintf(`
import {
  to = kea_dhcp4_subnet.test
  id = "%d"
}

resource "kea_dhcp4_subnet" "test" {
  id                 = %[1]d
  subnet             = "10.67.30.0/24"
  boot_file_name     = %q
  max_valid_lifetime = 9000

  option_data {
    name = "domain-name"
    data = "acc.example"
  }

  pools {
    pool = "10.67.30.10 - %s"
  }
}
`, id, bootFileName, lastAddress)
	}
	check := func(want map[string]any) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if got := testAccMemfileSubnet(t, id); !reflect.DeepEqual(got, want) {
				return fmt.Errorf("subnet in Kea:\n got %v\nwant %v", got, want)
			}

			got := testAccMemfileFileSubnet(t, id)
			delete(got, "reservations")
			if !reflect.DeepEqual(got, want) {
				return fmt.Errorf("subnet in the configuration file:\n got %v\nwant %v", got, want)
			}
			return nil
		}
	}

	withBootFile := testAccMemfileSubnet(t, id)
	withBootFile["boot-file-name"] = "pxelinux.0"

	resized := testAccMemfileSubnet(t, id)
	resized["boot-file-name"] = "pxelinux.0"
	resized["pools"].([]any)[0].(map[string]any)["pool"] = "10.67.30.10-10.67.30.30"

	update := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction("kea_dhcp4_subnet.test", plancheck.ResourceActionUpdate),
		},
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:           config("pxelinux.0", "10.67.30.20"),
				ConfigPlanChecks: update,
				Check:            check(withBootFile),
			},
			{
				Config:           config("pxelinux.0", "10.67.30.30"),
				ConfigPlanChecks: update,
				Check:            check(resized),
			},
		},
	})
}

func TestAccSubnet_changePrefixKeepsReservations(t *testing.T) {
	acctest.PreCheckMemfile(t)

	const id = 131
	config := func(subnet, pool string) string {
		return acctest.ProviderConfigMemfile() + fmt.Sprintf(`
resource "kea_dhcp4_subnet" "test" {
  id     = %d
  subnet = %q

  pools {
    pool = %q
  }
}
`, id, subnet, pool)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("10.67.31.0/25", "10.67.31.10 - 10.67.31.20"),
				PostApplyFunc: func() {
					ip := netip.MustParseAddr("10.67.31.30")
					err := testAccMemfileClient().AddReservation(context.Background(), kea.OperationTargetMemory, keadhcp4.Reservation{
						SubnetID:  id,
						HWAddress: kea.ByteString{0x02, 0xac, 0x10, 0x00, 0x01, 0x31},
						IPAddress: &ip,
					})
					if err != nil {
						t.Fatalf("failed to add reservation: %v", err)
					}
				},
			},
			{
				Config:      config("10.67.32.0/24", "10.67.32.10 - 10.67.32.20"),
				ExpectError: regexp.MustCompile(`reservations\s+outside\s+10\.67\.32\.0/24,\s+delete\s+them\s+first:\s+10\.67\.31\.30`),
			},
			{
				PreConfig: func() {
					if got := testAccMemfileSubnet(t, id)["subnet"]; got != "10.67.31.0/25" {
						t.Fatalf("subnet in Kea has prefix %v", got)
					}
				},
				Config: config("10.67.31.0/24", "10.67.31.10 - 10.67.31.20"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("kea_dhcp4_subnet.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: func(*terraform.State) error {
					if got := testAccMemfileSubnet(t, id)["subnet"]; got != "10.67.31.0/24" {
						return fmt.Errorf("subnet in Kea has prefix %v", got)
					}
					hosts := testAccMemfileCommand(t, "reservation-get-all", fmt.Sprintf(`{"subnet-id": %d, "operation-target": "memory"}`, id))
					if hosts == nil || len(hosts["hosts"].([]any)) != 1 {
						return fmt.Errorf("reservation not in Kea: %v", hosts)
					}

					subnet := testAccMemfileFileSubnet(t, id)
					if subnet["subnet"] != "10.67.31.0/24" || len(subnet["reservations"].([]any)) != 1 {
						return fmt.Errorf("subnet in the configuration file: %v", subnet)
					}
					return nil
				},
			},
		},
	})
}

func testAccMemfileCommand(t *testing.T, command, arguments string) map[string]any {
	t.Helper()

	transport := &kea.HTTPTransport{Endpoint: os.Getenv("KEA_DHCP4_MEMFILE_ADDRESS")}
	result, err := kea.ExecWithResponse[map[string]any](context.Background(), transport, command, json.RawMessage(arguments))
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	if result == nil {
		return nil
	}
	return *result
}

func testAccMemfileSubnet(t *testing.T, id int) map[string]any {
	t.Helper()

	result := testAccMemfileCommand(t, "subnet4-get", fmt.Sprintf(`{"id": %d}`, id))
	if result == nil {
		t.Fatalf("subnet %d not found", id)
	}
	return result["subnet4"].([]any)[0].(map[string]any)
}

func testAccMemfileFileSubnet(t *testing.T, id int) map[string]any {
	t.Helper()

	path := os.Getenv("KEA_DHCP4_MEMFILE_CONFIG_FILE")
	if path == "" {
		t.Skip("KEA_DHCP4_MEMFILE_CONFIG_FILE must be set to the host path of the configuration file of the server without a hosts database")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Dhcp4 struct {
			Subnet4 []map[string]any `json:"subnet4"`
		} `json:"Dhcp4"`
	}
	if err := json.Unmarshal(content, &config); err != nil {
		t.Fatal(err)
	}
	for _, subnet := range config.Dhcp4.Subnet4 {
		if subnet["id"] == float64(id) {
			return subnet
		}
	}
	t.Fatalf("subnet %d not in %s", id, path)
	return nil
}
