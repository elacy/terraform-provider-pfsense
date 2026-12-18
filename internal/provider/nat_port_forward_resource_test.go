package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// portForwardMock emulates the port forward endpoints of the pfSense REST API,
// including its handling of associated_rule_id: `new` is replaced with a
// generated rule ID on create, but stored as given on update. It also emulates
// the creation record: pfSense writes one on create, and on the first update
// of a rule that lacks one; until then it reports the time of each read as
// created_time, and no created_by.
type portForwardMock struct {
	mu      sync.Mutex
	rules   []map[string]any
	linked  int
	patches int
	clock   int64
}

// now advances the mock's clock, so every read and write sees a new time.
func (m *portForwardMock) now() int64 {
	m.clock++
	return m.clock
}

// recordCreation gives a rule the creation record pfSense writes.
func (m *portForwardMock) recordCreation(rule map[string]any) {
	rule["created_time"] = m.now()
	rule["created_by"] = "admin@192.0.2.1 (API)"
}

func (m *portForwardMock) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		m.mu.Lock()
		defer m.mu.Unlock()

		switch {
		case r.URL.Path == firewallNATPortForwardPlural && r.Method == http.MethodGet:
			out := []map[string]any{}
			for i := range m.rules {
				out = append(out, m.withID(i))
			}
			writeEnvelope(w, 200, out)

		case r.URL.Path == firewallNATPortForwardSingular && r.Method == http.MethodPost:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeEnvelope(w, 400, nil)
				return
			}
			delete(body, "apply")
			if body["associated_rule_id"] == associatedRuleNew {
				m.linked++
				body["associated_rule_id"] = fmt.Sprintf("nat_%d", m.linked)
			}
			m.recordCreation(body)
			m.rules = append(m.rules, body)
			writeEnvelope(w, 200, m.withID(len(m.rules)-1))

		case r.URL.Path == firewallNATPortForwardSingular && r.Method == http.MethodPatch:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeEnvelope(w, 400, nil)
				return
			}
			idx := int(body["id"].(float64))
			if idx < 0 || idx >= len(m.rules) {
				writeEnvelope(w, 404, nil)
				return
			}
			delete(body, "apply")
			delete(body, "id")
			for k, v := range body {
				m.rules[idx][k] = v
			}
			if _, ok := m.rules[idx]["created_by"]; !ok {
				m.recordCreation(m.rules[idx])
			}
			m.patches++
			writeEnvelope(w, 200, m.withID(idx))

		case r.URL.Path == firewallNATPortForwardSingular && r.Method == http.MethodDelete:
			idx, err := strconv.Atoi(r.URL.Query().Get("id"))
			if err != nil || idx < 0 || idx >= len(m.rules) {
				writeEnvelope(w, 404, nil)
				return
			}
			m.rules = append(m.rules[:idx], m.rules[idx+1:]...)
			writeEnvelope(w, 200, nil)

		default:
			writeEnvelope(w, 404, nil)
		}
	})
}

// withID returns a copy of rule i carrying its array index as `id`, as the API
// reports it.
func (m *portForwardMock) withID(i int) map[string]any {
	out := map[string]any{"id": i}
	for k, v := range m.rules[i] {
		out[k] = v
	}
	if _, ok := out["created_by"]; !ok {
		out["created_time"] = m.now()
	}
	return out
}

// seed adds a rule that already exists on the box, as created outside Terraform
// by a tool that wrote no creation record.
func (m *portForwardMock) seed(port, associatedRuleID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules = append(m.rules, map[string]any{
		"interface":          "wan",
		"ipprotocol":         "inet",
		"protocol":           "tcp",
		"source":             "any",
		"destination":        "wan:ip",
		"destination_port":   port,
		"target":             "192.168.10.70",
		"local_port":         "80",
		"descr":              "forward " + port,
		"associated_rule_id": associatedRuleID,
	})
}

// checkRules asserts on the rules stored on the mock box, bypassing Terraform
// state so the test observes what the provider actually sent.
func (m *portForwardMock) checkRules(check func(rules []map[string]any) error) resource.TestCheckFunc {
	return func(*terraform.State) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		return check(m.rules)
	}
}

func portForwardProviderHCL(url string) string {
	return fmt.Sprintf(`
provider "pfsense" {
  url     = %q
  api_key = "test-key"
}
`, url)
}

// portForwardHCL renders a port forward on the WAN address that differs from
// its siblings only in name, destination port and target.
func portForwardHCL(name, port, target string) string {
	return fmt.Sprintf(`
resource "pfsense_firewall_nat_port_forward" %q {
  interface          = "wan"
  ipprotocol         = "inet"
  protocol           = "tcp"
  source             = "any"
  destination        = "wan:ip"
  destination_port   = %q
  target             = %q
  local_port         = "80"
  descr              = "forward %s"
  associated_rule_id = "new"
}
`, name, port, target, port)
}

// TestNATPortForwardSharedTargetLifecycle covers forwards that share their
// interface, protocol, destination and target and differ only in port. Each
// must manage its own rule, and destroying one must leave the other in place.
// The post-apply plan check of every step also proves `new` causes no diff.
func TestNATPortForwardSharedTargetLifecycle(t *testing.T) {
	mock := &portForwardMock{}
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: portForwardProviderHCL(srv.URL) +
					portForwardHCL("a", "8013", "192.168.10.70") +
					portForwardHCL("b", "8017", "192.168.10.70"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pfsense_firewall_nat_port_forward.a", "id", "wan|tcp|wan:ip|8013"),
					resource.TestCheckResourceAttr("pfsense_firewall_nat_port_forward.b", "id", "wan|tcp|wan:ip|8017"),
					resource.TestCheckResourceAttr("pfsense_firewall_nat_port_forward.a", "destination_port", "8013"),
					resource.TestCheckResourceAttr("pfsense_firewall_nat_port_forward.b", "destination_port", "8017"),
					resource.TestCheckResourceAttr("pfsense_firewall_nat_port_forward.a", "associated_rule_id", associatedRuleNew),
					mock.checkRules(func(rules []map[string]any) error {
						if len(rules) != 2 || rules[0]["associated_rule_id"] == rules[1]["associated_rule_id"] {
							return fmt.Errorf("want two rules with distinct linked rules, got %v", rules)
						}
						return nil
					}),
				),
			},
			{
				Config: portForwardProviderHCL(srv.URL) + portForwardHCL("a", "8013", "192.168.10.70"),
				Check: mock.checkRules(func(rules []map[string]any) error {
					if len(rules) != 1 || rules[0]["destination_port"] != "8013" {
						return fmt.Errorf("want only the 8013 rule left, got %v", rules)
					}
					return nil
				}),
			},
		},
	})
}

// TestNATPortForwardUpdatesInPlace verifies that changing the target or the
// destination port updates the existing rule rather than replacing it, and
// that the update keeps the rule's link instead of sending `new`.
func TestNATPortForwardUpdatesInPlace(t *testing.T) {
	mock := &portForwardMock{}
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()

	const addr = "pfsense_firewall_nat_port_forward.a"
	keepsLinkedRule := mock.checkRules(func(rules []map[string]any) error {
		if len(rules) != 1 || rules[0]["associated_rule_id"] != "nat_1" {
			return fmt.Errorf("want one rule still linked to nat_1, got %v", rules)
		}
		return nil
	})

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: portForwardProviderHCL(srv.URL) + portForwardHCL("a", "8013", "192.168.10.70"),
			},
			{
				Config: portForwardProviderHCL(srv.URL) + portForwardHCL("a", "8013", "192.168.10.71"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "target", "192.168.10.71"),
					keepsLinkedRule,
				),
			},
			{
				Config: portForwardProviderHCL(srv.URL) + portForwardHCL("a", "8014", "192.168.10.71"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "wan|tcp|wan:ip|8014"),
					keepsLinkedRule,
				),
			},
		},
	})
}

// TestNATPortForwardImportKeepsLinkedRule adopts a rule that already has a
// linked firewall rule into a configuration that asks for `new`. The adoption
// converges state without a request to the box, and the rule keeps its link.
func TestNATPortForwardImportKeepsLinkedRule(t *testing.T) {
	mock := &portForwardMock{}
	mock.seed("8013", "nat_existing")
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: portForwardProviderHCL(srv.URL) + portForwardHCL("a", "8013", "192.168.10.70") + `
import {
  to = pfsense_firewall_nat_port_forward.a
  id = "wan|tcp|wan:ip|8013"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pfsense_firewall_nat_port_forward.a", "associated_rule_id", associatedRuleNew),
					mock.checkRules(func(rules []map[string]any) error {
						if len(rules) != 1 || rules[0]["associated_rule_id"] != "nat_existing" {
							return fmt.Errorf("want the imported rule still linked to nat_existing, got %v", rules)
						}
						if mock.patches != 0 {
							return fmt.Errorf("want no update requests, got %d", mock.patches)
						}
						return nil
					}),
				),
			},
		},
	})
}

// TestNATPortForwardUpdateRecordsCreation updates a rule that has no creation
// record. pfSense reports such a rule's created_time as the time of each read
// and writes a record on its first update, so that update must leave created_*
// unknown rather than promise the values in state. Once recorded, later updates
// keep them.
func TestNATPortForwardUpdateRecordsCreation(t *testing.T) {
	mock := &portForwardMock{}
	mock.seed("8014", "nat_existing")
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()

	const addr = "pfsense_firewall_nat_port_forward.a"
	importBlock := `
import {
  to = pfsense_firewall_nat_port_forward.a
  id = "wan|tcp|wan:ip|8014"
}
`
	var recordedTime string

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: portForwardProviderHCL(srv.URL) + portForwardHCL("a", "8014", "192.168.10.70") + importBlock,
				Check:  resource.TestCheckNoResourceAttr(addr, "created_by"),
			},
			{
				Config: portForwardProviderHCL(srv.URL) + portForwardHCL("a", "8014", "192.168.10.71") + importBlock,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(addr, tfjsonpath.New("created_time")),
						plancheck.ExpectUnknownValue(addr, tfjsonpath.New("created_by")),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "created_by", "admin@192.0.2.1 (API)"),
					resource.TestCheckResourceAttrWith(addr, "created_time", func(v string) error {
						recordedTime = v
						return nil
					}),
				),
			},
			{
				Config: portForwardProviderHCL(srv.URL) + portForwardHCL("a", "8014", "192.168.10.72") + importBlock,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("created_by"), knownvalue.StringExact("admin@192.0.2.1 (API)")),
					},
				},
				Check: resource.TestCheckResourceAttrWith(addr, "created_time", func(v string) error {
					if v != recordedTime {
						return fmt.Errorf("created_time changed from %s to %s after the record was written", recordedTime, v)
					}
					return nil
				}),
			},
		},
	})
}

// TestNATPortForwardAmbiguousKey verifies that a key matching several rules is
// an error rather than a silent choice of one of them.
func TestNATPortForwardAmbiguousKey(t *testing.T) {
	mock := &portForwardMock{}
	mock.seed("8013", "nat_a")
	mock.seed("8013", "nat_b")
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: portForwardProviderHCL(srv.URL) + portForwardHCL("a", "8013", "192.168.10.70") + `
import {
  to = pfsense_firewall_nat_port_forward.a
  id = "wan|tcp|wan:ip|8013"
}
`,
				ExpectError: regexp.MustCompile(`more than one object`),
			},
		},
	})
}

func TestRequiresReplaceToLinkNewRule(t *testing.T) {
	cases := []struct {
		name        string
		state       types.String
		config      types.String
		wantReplace bool
	}{
		{"create", types.StringNull(), types.StringValue("new"), false},
		{"already linked by new", types.StringValue("new"), types.StringValue("new"), false},
		{"already linked by id", types.StringValue("nat_1"), types.StringValue("new"), false},
		{"no linked rule", types.StringValue(""), types.StringValue("new"), true},
		{"passes without rule", types.StringValue("pass"), types.StringValue("new"), true},
		{"new not requested", types.StringValue(""), types.StringValue("pass"), false},
		{"unset", types.StringValue(""), types.StringNull(), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := planmodifier.StringRequest{StateValue: tc.state, ConfigValue: tc.config}
			resp := &planmodifier.StringResponse{}
			requiresReplaceToLinkNewRule{}.PlanModifyString(context.Background(), req, resp)
			if resp.RequiresReplace != tc.wantReplace {
				t.Errorf("RequiresReplace = %v, want %v", resp.RequiresReplace, tc.wantReplace)
			}
		})
	}
}
