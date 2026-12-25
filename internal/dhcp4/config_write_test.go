package dhcp4_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/wfdewith/terraform-provider-kea/internal/acctest"
)

type writeFailure int

const (
	writeWorks writeFailure = iota
	writeFailsAfterChange
	writeFailsAlways
)

type configWriteProxy struct {
	*httptest.Server

	mu      sync.Mutex
	failure writeFailure
	// change not written yet
	unsaved bool
}

func newConfigWriteProxy(t *testing.T, addressVariable string) *configWriteProxy {
	t.Helper()

	address := os.Getenv(addressVariable)
	if address == "" {
		t.Skipf("%s must be set for acceptance tests", addressVariable)
	}

	p := &configWriteProxy{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()

		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var command struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(body, &command); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		if command.Command == "config-write" {
			if p.failure == writeFailsAlways || (p.failure == writeFailsAfterChange && p.unsaved) {
				_, _ = io.WriteString(w, `[{"result": 1, "text": "no space left on device"}]`)
				return
			}
			p.unsaved = false
		}

		resp, err := http.Post(address, "application/json", bytes.NewReader(body))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if regexp.MustCompile(`-(add|update|del)$`).MatchString(command.Command) {
			p.unsaved = true
		}
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *configWriteProxy) set(failure writeFailure) func() {
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.failure = failure
	}
}

func (p *configWriteProxy) checkSaved(want bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.unsaved == want {
		return fmt.Errorf("change written to disk = %t, want %t", !p.unsaved, want)
	}
	return nil
}

type configWriteCase struct {
	resourceName                  string
	config                        func(value string) string
	addressVariable, fileVariable string
}

func configWriteCases() map[string]configWriteCase {
	return map[string]configWriteCase{
		"subnet": {
			resourceName:    "kea_dhcp4_subnet.test",
			addressVariable: "KEA_DHCP4_ADDRESS",
			fileVariable:    "KEA_DHCP4_CONFIG_FILE",
			config: func(value string) string {
				return fmt.Sprintf(`
resource "kea_dhcp4_subnet" "test" {
  id             = 140
  subnet         = "10.67.40.0/24"
  boot_file_name = %q
}
`, value)
			},
		},
		"client_class": {
			resourceName:    "kea_dhcp4_client_class.test",
			addressVariable: "KEA_DHCP4_ADDRESS",
			fileVariable:    "KEA_DHCP4_CONFIG_FILE",
			config: func(value string) string {
				return fmt.Sprintf(`
resource "kea_dhcp4_client_class" "test" {
  name           = "acc-config-write"
  boot_file_name = %q
}
`, value)
			},
		},
		"reservation": {
			resourceName: "kea_dhcp4_reservation.test",
			// not in the configuration with a hosts database
			addressVariable: "KEA_DHCP4_MEMFILE_ADDRESS",
			fileVariable:    "KEA_DHCP4_MEMFILE_CONFIG_FILE",
			config: func(value string) string {
				return fmt.Sprintf(`
resource "kea_dhcp4_reservation" "test" {
  subnet_id      = 1
  hw_address     = "02:ac:10:00:01:40"
  boot_file_name = %q
}
`, value)
			},
		},
	}
}

func forEachConfigWriteCase(t *testing.T, test func(t *testing.T, proxy *configWriteProxy, name string, config func(string) string, saved func(value string, present bool) resource.TestCheckFunc)) {
	for name, tc := range configWriteCases() {
		t.Run(name, func(t *testing.T) {
			proxy := newConfigWriteProxy(t, tc.addressVariable)
			config := func(value string) string {
				provider := fmt.Sprintf("provider \"kea\" {\n  dhcp4 = { address = %q }\n}\n", proxy.URL)
				if value == "" {
					return provider
				}
				return provider + tc.config(value)
			}
			saved := func(value string, present bool) resource.TestCheckFunc {
				return func(*terraform.State) error {
					if err := proxy.checkSaved(true); err != nil {
						return err
					}
					file := os.Getenv(tc.fileVariable)
					if file == "" {
						return nil
					}
					content, err := os.ReadFile(file)
					if err != nil {
						return err
					}
					if strings.Contains(string(content), value) != present {
						return fmt.Errorf("%q in %s = %t, want %t", value, file, !present, present)
					}
					return nil
				}
			}
			test(t, proxy, tc.resourceName, config, saved)
		})
	}
}

func expectAction(resourceName string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, action)},
	}
}

func expectNoChange() resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
}

var errNotWritten = regexp.MustCompile(`but\s+config-write\s+failed`)

func TestAccConfigWrite_retryUpdate(t *testing.T) {
	forEachConfigWriteCase(t, func(t *testing.T, proxy *configWriteProxy, name string, config func(string) string, saved func(string, bool) resource.TestCheckFunc) {
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
			Steps: []resource.TestStep{
				{Config: config("acc-write-before"), Check: saved("acc-write-before", true)},
				{
					PreConfig:   proxy.set(writeFailsAfterChange),
					Config:      config("acc-write-after"),
					ExpectError: errNotWritten,
				},
				{
					PreConfig: func() {
						if err := proxy.checkSaved(false); err != nil {
							t.Fatal(err)
						}
						proxy.set(writeWorks)()
					},
					Config:           config("acc-write-after"),
					ConfigPlanChecks: expectAction(name, plancheck.ResourceActionUpdate),
					Check:            saved("acc-write-after", true),
				},
				{Config: config("acc-write-after"), ConfigPlanChecks: expectNoChange()},
			},
		})
	})
}

func TestAccConfigWrite_retryCreate(t *testing.T) {
	forEachConfigWriteCase(t, func(t *testing.T, proxy *configWriteProxy, name string, config func(string) string, saved func(string, bool) resource.TestCheckFunc) {
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
			Steps: []resource.TestStep{
				{
					PreConfig:          proxy.set(writeFailsAfterChange),
					Config:             config("acc-write-create"),
					Check:              func(*terraform.State) error { return proxy.checkSaved(false) },
					ExpectNonEmptyPlan: true,
				},
				{
					PreConfig:        proxy.set(writeWorks),
					Config:           config("acc-write-create"),
					ConfigPlanChecks: expectAction(name, plancheck.ResourceActionUpdate),
					Check:            saved("acc-write-create", true),
				},
				{Config: config("acc-write-create"), ConfigPlanChecks: expectNoChange()},
			},
		})
	})
}

func TestAccConfigWrite_retryDelete(t *testing.T) {
	forEachConfigWriteCase(t, func(t *testing.T, proxy *configWriteProxy, name string, config func(string) string, saved func(string, bool) resource.TestCheckFunc) {
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
			Steps: []resource.TestStep{
				{Config: config("acc-write-delete")},
				{
					PreConfig:   proxy.set(writeFailsAfterChange),
					Config:      config(""),
					ExpectError: errNotWritten,
				},
				{
					PreConfig:        proxy.set(writeWorks),
					Config:           config(""),
					ConfigPlanChecks: expectAction(name, plancheck.ResourceActionDestroy),
					Check:            saved("acc-write-delete", false),
				},
				{Config: config(""), ConfigPlanChecks: expectNoChange()},
			},
		})
	})
}

func TestAccConfigWrite_createAfterUnsavedDelete(t *testing.T) {
	forEachConfigWriteCase(t, func(t *testing.T, proxy *configWriteProxy, name string, config func(string) string, saved func(string, bool) resource.TestCheckFunc) {
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
			Steps: []resource.TestStep{
				{Config: config("acc-write-again")},
				{
					PreConfig:   proxy.set(writeFailsAfterChange),
					Config:      config(""),
					ExpectError: errNotWritten,
				},
				{
					PreConfig:        proxy.set(writeWorks),
					Config:           config("acc-write-again"),
					ConfigPlanChecks: expectAction(name, plancheck.ResourceActionDestroyBeforeCreate),
					Check:            saved("acc-write-again", true),
				},
				{Config: config("acc-write-again"), ConfigPlanChecks: expectNoChange()},
			},
		})
	})
}

func TestAccConfigWrite_failsBeforeChange(t *testing.T) {
	refused := regexp.MustCompile(`so\s+nothing\s+was\s+changed`)

	forEachConfigWriteCase(t, func(t *testing.T, proxy *configWriteProxy, name string, config func(string) string, saved func(string, bool) resource.TestCheckFunc) {
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
			Steps: []resource.TestStep{
				{PreConfig: proxy.set(writeFailsAlways), Config: config("acc-write-refused"), ExpectError: refused},
				{
					PreConfig:        proxy.set(writeWorks),
					Config:           config("acc-write-refused"),
					ConfigPlanChecks: expectAction(name, plancheck.ResourceActionCreate),
					Check:            saved("acc-write-refused", true),
				},
				{PreConfig: proxy.set(writeFailsAlways), Config: config("acc-write-changed"), ExpectError: refused},
				{Config: config(""), ExpectError: refused},
				{
					PreConfig:        proxy.set(writeWorks),
					Config:           config("acc-write-refused"),
					ConfigPlanChecks: expectNoChange(),
				},
			},
		})
	})
}
