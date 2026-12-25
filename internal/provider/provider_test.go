package provider_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/wfdewith/terraform-provider-kea/internal/acctest"
)

func TestProvider(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig(),
			},
		},
	})
}

func TestAccProvider_unknownConfig(t *testing.T) {
	testCases := map[string]string{
		"attribute": `{ address = terraform_data.address.output }`,
		"object":    `terraform_data.address.output == "" ? null : { address = terraform_data.address.output }`,
	}

	for name, dhcp4 := range testCases {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: `
resource "terraform_data" "address" {
  input = "http://192.0.2.1:8000"
}

provider "kea" {
  dhcp4 = ` + dhcp4 + `
}

data "kea_dhcp4_config_hash" "test" {}
`,
						ExpectError: regexp.MustCompile("Unknown Provider Configuration"),
					},
				},
			})
		})
	}
}
