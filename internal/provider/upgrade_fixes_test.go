package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	tfresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// TestDHCPServerPayloadOmitsUnsetStaticMap verifies that leaving `staticmap`
// unset omits the key from the API payload (so existing mappings managed by
// pfsense_services_dhcp_static_mapping are never wiped), while an explicit
// list — including [] — is sent verbatim.
func TestDHCPServerPayloadOmitsUnsetStaticMap(t *testing.T) {
	r := &dhcpServerResource{}
	objType := types.ObjectType{AttrTypes: dhcpStaticMapAttrTypes}

	pNull := r.payload(dhcpServerModel{
		Interface: types.StringValue("lan"),
		StaticMap: types.ListNull(objType),
	})
	if _, ok := pNull["staticmap"]; ok {
		t.Errorf("payload included staticmap when null: %#v", pNull["staticmap"])
	}

	pUnknown := r.payload(dhcpServerModel{
		Interface: types.StringValue("lan"),
		StaticMap: types.ListUnknown(objType),
	})
	if _, ok := pUnknown["staticmap"]; ok {
		t.Errorf("payload included staticmap when unknown: %#v", pUnknown["staticmap"])
	}

	pEmpty := r.payload(dhcpServerModel{
		Interface: types.StringValue("lan"),
		StaticMap: types.ListValueMust(objType, []attr.Value{}),
	})
	raw, ok := pEmpty["staticmap"]
	if !ok {
		t.Fatalf("payload omitted staticmap when explicitly set to []")
	}
	slice, ok := raw.([]map[string]any)
	if !ok || len(slice) != 0 {
		t.Errorf("payload[staticmap] = %#v, want empty []map[string]any", raw)
	}
}

// networkInterfaceMock emulates /api/v2/interfaces and /api/v2/interface,
// assigning pfSense logical IDs (opt1, opt2, ...) separate from the device `if`.
type networkInterfaceMock struct {
	mu    sync.Mutex
	next  int
	items []map[string]any
}

func (m *networkInterfaceMock) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		m.mu.Lock()
		defer m.mu.Unlock()

		switch {
		case r.URL.Path == "/api/v2/interfaces" && r.Method == http.MethodGet:
			filter := r.URL.Query().Get("if__exact")
			out := []map[string]any{}
			for _, a := range m.items {
				if filter != "" && a["if"] != filter {
					continue
				}
				cp := map[string]any{}
				for k, v := range a {
					cp[k] = v
				}
				out = append(out, cp)
			}
			writeEnvelope(w, 200, out)

		case r.URL.Path == "/api/v2/interface" && r.Method == http.MethodPost:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeEnvelope(w, 400, nil)
				return
			}
			delete(body, "apply")
			m.next++
			body["id"] = fmt.Sprintf("opt%d", m.next)
			m.items = append(m.items, body)
			writeEnvelope(w, 200, body)

		case r.URL.Path == "/api/v2/interface" && r.Method == http.MethodPatch:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeEnvelope(w, 400, nil)
				return
			}
			targetID, _ := body["id"].(string)
			delete(body, "apply")
			delete(body, "id")
			for i, a := range m.items {
				if a["id"] == targetID {
					for k, v := range body {
						m.items[i][k] = v
					}
					writeEnvelope(w, 200, m.items[i])
					return
				}
			}
			writeEnvelope(w, 404, nil)

		case r.URL.Path == "/api/v2/interface" && r.Method == http.MethodDelete:
			targetID := r.URL.Query().Get("id")
			for i, a := range m.items {
				if a["id"] == targetID {
					m.items = append(m.items[:i], m.items[i+1:]...)
					writeEnvelope(w, 200, nil)
					return
				}
			}
			writeEnvelope(w, 404, nil)

		default:
			writeEnvelope(w, 404, nil)
		}
	})
}

// TestAccNetworkInterfaceAssignedID verifies that pfsense_network_interface
// exposes the pfSense logical assignment ID (`opt1`, etc.) in `assigned_id`,
// keeps it stable across in-place updates, and exposes it in pfsense_interfaces.
func TestAccNetworkInterfaceAssignedID(t *testing.T) {
	mock := &networkInterfaceMock{}
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()

	cfg := func(descr string) string {
		return fmt.Sprintf(`
provider "pfsense" {
  url     = %q
  api_key = "test-key"
}

resource "pfsense_network_interface" "vlan" {
  if     = "ix0.3902"
  descr  = %q
  typev4 = "static"
  ipaddr = "10.233.2.1"
  subnet = 24
  enable = true
}

data "pfsense_interfaces" "all" {
  depends_on = [pfsense_network_interface.vlan]
}
`, srv.URL, descr)
	}

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg("TV"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pfsense_network_interface.vlan", "id", "ix0.3902"),
					resource.TestCheckResourceAttr("pfsense_network_interface.vlan", "assigned_id", "opt1"),
					resource.TestCheckResourceAttr("data.pfsense_interfaces.all", "interfaces.0.id", "opt1"),
					resource.TestCheckResourceAttr("data.pfsense_interfaces.all", "interfaces.0.if", "ix0.3902"),
				),
			},
			{
				Config: cfg("TVUpdated"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("pfsense_network_interface.vlan", plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue("pfsense_network_interface.vlan", tfjsonpath.New("assigned_id"), knownvalue.StringExact("opt1")),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pfsense_network_interface.vlan", "assigned_id", "opt1"),
					resource.TestCheckResourceAttr("pfsense_network_interface.vlan", "descr", "TVUpdated"),
				),
			},
		},
	})
}

// firewallRuleMock emulates /api/v2/firewall/rules and /api/v2/firewall/rule
// with pfSense-style numeric `tracker` IDs and array-index `id`s.
type firewallRuleMock struct {
	mu             sync.Mutex
	tracker        int64
	deletes        int
	injectEmptyTag bool
	items          []map[string]any
}

func (m *firewallRuleMock) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		m.mu.Lock()
		defer m.mu.Unlock()

		switch {
		case r.URL.Path == "/api/v2/firewall/rules" && r.Method == http.MethodGet:
			trackerFilter := r.URL.Query().Get("tracker__exact")
			descrFilter := r.URL.Query().Get("descr__exact")
			out := []map[string]any{}
			for i, a := range m.items {
				if trackerFilter != "" && objectKey(a, "tracker") != trackerFilter {
					continue
				}
				if descrFilter != "" && objectKey(a, "descr") != descrFilter {
					continue
				}
				cp := map[string]any{"id": i}
				for k, v := range a {
					cp[k] = v
				}
				out = append(out, cp)
			}
			writeEnvelope(w, 200, out)

		case r.URL.Path == "/api/v2/firewall/rule" && r.Method == http.MethodPost:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeEnvelope(w, 400, nil)
				return
			}
			delete(body, "apply")
			if m.tracker == 0 {
				m.tracker = 1760000000
			}
			m.tracker++
			body["tracker"] = m.tracker
			if m.injectEmptyTag {
				if _, ok := body["tag"]; !ok {
					body["tag"] = ""
				}
			}
			m.items = append(m.items, body)
			idx := len(m.items) - 1
			resp := map[string]any{"id": idx}
			for k, v := range body {
				resp[k] = v
			}
			writeEnvelope(w, 200, resp)

		case r.URL.Path == "/api/v2/firewall/rule" && r.Method == http.MethodPatch:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeEnvelope(w, 400, nil)
				return
			}
			idx := int(body["id"].(float64))
			if idx < 0 || idx >= len(m.items) {
				writeEnvelope(w, 404, nil)
				return
			}
			delete(body, "apply")
			delete(body, "id")
			for k, v := range body {
				m.items[idx][k] = v
			}
			resp := map[string]any{"id": idx}
			for k, v := range m.items[idx] {
				resp[k] = v
			}
			writeEnvelope(w, 200, resp)

		case r.URL.Path == "/api/v2/firewall/rule" && r.Method == http.MethodDelete:
			idx, err := strconv.Atoi(r.URL.Query().Get("id"))
			if err != nil || idx < 0 || idx >= len(m.items) {
				writeEnvelope(w, 404, nil)
				return
			}
			m.deletes++
			m.items = append(m.items[:idx], m.items[idx+1:]...)
			writeEnvelope(w, 200, nil)

		default:
			writeEnvelope(w, 404, nil)
		}
	})
}

// TestAccFirewallRuleTrackerAndInPlaceRename verifies that firewall rules
// capture pfSense's immutable `tracker`, tolerate duplicate descriptions
// without colliding, and rename `descr` in place with zero delete/recreate.
func TestAccFirewallRuleTrackerAndInPlaceRename(t *testing.T) {
	mock := &firewallRuleMock{}
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()

	cfg := func(descrA, descrB string) string {
		return fmt.Sprintf(`
provider "pfsense" {
  url     = %q
  api_key = "test-key"
}

resource "pfsense_firewall_rule" "a" {
  type        = "pass"
  interface   = ["opt1"]
  ipprotocol  = "inet"
  source      = "10.0.1.0/24"
  destination = "any"
  descr       = %q
}

resource "pfsense_firewall_rule" "b" {
  depends_on  = [pfsense_firewall_rule.a]
  type        = "pass"
  interface   = ["opt2"]
  ipprotocol  = "inet"
  source      = "10.0.2.0/24"
  destination = "any"
  descr       = %q
}
`, srv.URL, descrA, descrB)
	}

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Both rules start with the same description; tracker keeps them distinct.
				Config: cfg("Internet Access", "Internet Access"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pfsense_firewall_rule.a", "tracker", "1760000001"),
					resource.TestCheckResourceAttr("pfsense_firewall_rule.b", "tracker", "1760000002"),
					resource.TestCheckResourceAttr("pfsense_firewall_rule.a", "source", "10.0.1.0/24"),
					resource.TestCheckResourceAttr("pfsense_firewall_rule.b", "source", "10.0.2.0/24"),
				),
			},
			{
				// Renaming both rules must update in place without deleting either rule.
				Config: cfg("OPT1 - Internet Access", "OPT2 - Internet Access"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("pfsense_firewall_rule.a", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("pfsense_firewall_rule.b", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pfsense_firewall_rule.a", "tracker", "1760000001"),
					resource.TestCheckResourceAttr("pfsense_firewall_rule.b", "tracker", "1760000002"),
					resource.TestCheckResourceAttr("pfsense_firewall_rule.a", "descr", "OPT1 - Internet Access"),
					resource.TestCheckResourceAttr("pfsense_firewall_rule.b", "descr", "OPT2 - Internet Access"),
					resource.TestCheckResourceAttr("pfsense_firewall_rule.a", "id", "OPT1 - Internet Access"),
					resource.TestCheckResourceAttr("pfsense_firewall_rule.b", "id", "OPT2 - Internet Access"),
				),
			},
			{
				// Import by numeric tracker ID works and matches state.
				ResourceName:      "pfsense_firewall_rule.a",
				ImportState:       true,
				ImportStateId:     "1760000001",
				ImportStateVerify: true,
			},
		},
	})
}

// TestMoveStateRenamedResources verifies that all four renamed v1 -> v2
// resources implement ResourceWithMoveState and migrate v0 raw state in place.
func TestMoveStateRenamedResources(t *testing.T) {
	ctx := context.Background()

	runMove := func(t *testing.T, r tfresource.ResourceWithMoveState, sourceType string, rawMap map[string]any) tfsdk.State {
		t.Helper()
		movers := r.MoveState(ctx)
		if len(movers) != 1 || movers[0].SourceSchema == nil {
			t.Fatalf("expected 1 StateMover with SourceSchema for %s", sourceType)
		}
		rawJSON, err := json.Marshal(rawMap)
		if err != nil {
			t.Fatalf("marshal raw state: %v", err)
		}
		raw := &tfprotov6.RawState{JSON: rawJSON}
		srcVal, err := raw.UnmarshalWithOpts(
			movers[0].SourceSchema.Type().TerraformType(ctx),
			tfprotov6.UnmarshalOpts{
				ValueFromJSONOpts: tftypes.ValueFromJSONOpts{IgnoreUndefinedAttributes: true},
			},
		)
		if err != nil {
			t.Fatalf("unmarshal raw state: %v", err)
		}

		var sresp tfresource.SchemaResponse
		r.Schema(ctx, tfresource.SchemaRequest{}, &sresp)

		req := tfresource.MoveStateRequest{
			SourceProviderAddress: "registry.terraform.io/elacy/pfsense",
			SourceTypeName:        sourceType,
			SourceSchemaVersion:   0,
			SourceRawState:        raw,
			SourceState:           &tfsdk.State{Raw: srcVal, Schema: *movers[0].SourceSchema},
		}
		resp := tfresource.MoveStateResponse{
			TargetState: tfsdk.State{Schema: sresp.Schema},
		}
		movers[0].StateMover(ctx, req, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("MoveState(%s) diagnostics: %s", sourceType, resp.Diagnostics)
		}
		return resp.TargetState
	}

	t.Run("pfsense_interface", func(t *testing.T) {
		st := runMove(t, &networkInterfaceResource{}, "pfsense_interface", map[string]any{
			"id":          "opt7",
			"if":          "bridge0",
			"description": "Bridge",
			"type":        "staticv4",
			"ip_address":  "10.233.0.1",
			"subnet":      24,
			"enable":      true,
		})
		var got networkInterfaceModel
		if diags := st.Get(ctx, &got); diags.HasError() {
			t.Fatalf("decode target state: %s", diags)
		}
		if got.ID.ValueString() != "bridge0" || got.AssignedID.ValueString() != "opt7" || got.Typev4.ValueString() != "static" {
			t.Errorf("got ID=%q AssignedID=%q Typev4=%q", got.ID.ValueString(), got.AssignedID.ValueString(), got.Typev4.ValueString())
		}
	})

	t.Run("pfsense_dhcp_server", func(t *testing.T) {
		st := runMove(t, &dhcpServerResource{}, "pfsense_dhcp_server", map[string]any{
			"id":         "opt7",
			"interface":  "opt7",
			"enable":     true,
			"range_from": "10.233.0.128",
			"range_to":   "10.233.0.254",
		})
		var got dhcpServerModel
		if diags := st.Get(ctx, &got); diags.HasError() {
			t.Fatalf("decode target state: %s", diags)
		}
		if got.ID.ValueString() != "opt7" || got.Interface.ValueString() != "opt7" {
			t.Errorf("got ID=%q Interface=%q", got.ID.ValueString(), got.Interface.ValueString())
		}
	})

	t.Run("pfsense_dhcp_static_mapping", func(t *testing.T) {
		st := runMove(t, &dhcpStaticMappingResource{}, "pfsense_dhcp_static_mapping", map[string]any{
			"id":                "opt7.e4:38:83:5e:9a:45",
			"interface":         "opt7",
			"mac":               "e4:38:83:5e:9a:45",
			"client_identifier": "bridge.ap-6e",
			"ip_address":        "10.233.0.3",
		})
		var got dhcpStaticMappingModel
		if diags := st.Get(ctx, &got); diags.HasError() {
			t.Fatalf("decode target state: %s", diags)
		}
		if got.ID.ValueString() != "opt7|e4:38:83:5e:9a:45" || got.ParentID.ValueString() != "opt7" || got.Ipaddr.ValueString() != "10.233.0.3" {
			t.Errorf("got ID=%q ParentID=%q Ipaddr=%q", got.ID.ValueString(), got.ParentID.ValueString(), got.Ipaddr.ValueString())
		}
	})

	t.Run("pfsense_unbound_host_override", func(t *testing.T) {
		st := runMove(t, &dnsResolverHostOverrideResource{}, "pfsense_unbound_host_override", map[string]any{
			"id":           "router.lacy.ie",
			"dns":          "router.lacy.ie",
			"description":  "PFSense Router",
			"ip_addresses": []string{"10.233.8.1"},
		})
		var got dnsResolverHostOverrideModel
		if diags := st.Get(ctx, &got); diags.HasError() {
			t.Fatalf("decode target state: %s", diags)
		}
		if got.ID.ValueString() != "router|lacy.ie" || got.Host.ValueString() != "router" || got.Domain.ValueString() != "lacy.ie" {
			t.Errorf("got ID=%q Host=%q Domain=%q", got.ID.ValueString(), got.Host.ValueString(), got.Domain.ValueString())
		}
	})
}

func TestListValuePreservingNull(t *testing.T) {
	ctx := context.Background()

	// Empty API slice preserves null when prior state is null/unknown,
	// and preserves [] when prior state is explicitly [].
	gotNull := strListValuePreservingNull(ctx, types.ListNull(types.StringType), []string{})
	if !gotNull.IsNull() {
		t.Errorf("strListValuePreservingNull(null, []) = %v, want null", gotNull)
	}
	gotEmpty := strListValuePreservingNull(ctx, types.ListValueMust(types.StringType, []attr.Value{}), []string{})
	if gotEmpty.IsNull() || len(gotEmpty.Elements()) != 0 {
		t.Errorf("strListValuePreservingNull([], []) = %v, want []", gotEmpty)
	}

	objType := types.ObjectType{AttrTypes: dnsAliasAttrTypes}
	gotObjNull := objectsToListValuePreservingNull(ctx, types.ListNull(objType), []map[string]any{}, objType)
	if !gotObjNull.IsNull() {
		t.Errorf("objectsToListValuePreservingNull(null, []) = %v, want null", gotObjNull)
	}
	gotObjEmpty := objectsToListValuePreservingNull(ctx, types.ListValueMust(objType, []attr.Value{}), []map[string]any{}, objType)
	if gotObjEmpty.IsNull() || len(gotObjEmpty.Elements()) != 0 {
		t.Errorf("objectsToListValuePreservingNull([], []) = %v, want []", gotObjEmpty)
	}

	empty := ""
	nonEmpty := "mytag"
	if got := strValuePreservingNull(types.StringNull(), &empty); !got.IsNull() {
		t.Errorf("strValuePreservingNull(null, \"\") = %v, want null", got)
	}
	if got := strValuePreservingNull(types.StringValue(""), &empty); got.IsNull() || got.ValueString() != "" {
		t.Errorf("strValuePreservingNull(\"\", \"\") = %v, want \"\"", got)
	}
	if got := strValuePreservingNull(types.StringNull(), &nonEmpty); got.ValueString() != "mytag" {
		t.Errorf("strValuePreservingNull(null, \"mytag\") = %v, want \"mytag\"", got)
	}
}

// TestAccFirewallRuleEmptyTagNoDrift verifies that pfSense REST API v2 echoing
// `tag: ""` on firewall rules produces no perpetual diff whether `tag` is
// omitted in HCL or explicitly pinned to `""`.
func TestAccFirewallRuleEmptyTagNoDrift(t *testing.T) {
	mock := &firewallRuleMock{injectEmptyTag: true}
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()

	cfg := fmt.Sprintf(`
provider "pfsense" {
  url     = %q
  api_key = "test-key"
}

resource "pfsense_firewall_rule" "omitted_tag" {
  interface        = ["opt1"]
  ipprotocol       = "inet"
  type             = "pass"
  source           = "BridgeNetworkAlias"
  destination      = "(self)"
  destination_port = "53"
  descr            = "Bridge - DNS"
  protocol         = "udp"
  disabled         = false
  log              = false
  statetype        = "keep state"
  tcp_flags_any    = false
}

resource "pfsense_firewall_rule" "pinned_tag" {
  interface        = ["opt1"]
  ipprotocol       = "inet"
  type             = "pass"
  source           = "BridgeNetworkAlias"
  destination      = "(self)"
  destination_port = "853"
  descr            = "Bridge - DoT"
  protocol         = "tcp"
  disabled         = false
  log              = false
  tag              = ""
  statetype        = "keep state"
  tcp_flags_any    = false
}
`, srv.URL)

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
			},
		},
	})
}

func TestPreservingNullDefaults(t *testing.T) {
	sDef := "keep state"
	sCustom := "sloppy state"
	if got := strValuePreservingNullDefault(types.StringNull(), &sDef, "keep state"); !got.IsNull() {
		t.Errorf("strValuePreservingNullDefault(null, default) = %v, want null", got)
	}
	if got := strValuePreservingNullDefault(types.StringNull(), &sCustom, "keep state"); got.ValueString() != sCustom {
		t.Errorf("strValuePreservingNullDefault(null, custom) = %v, want %q", got, sCustom)
	}
	if got := strValuePreservingNullDefault(types.StringValue("keep state"), &sDef, "keep state"); got.ValueString() != sDef {
		t.Errorf("strValuePreservingNullDefault(pinned, default) = %v, want %q", got, sDef)
	}

	bFalse, bTrue := false, true
	if got := boolValuePreservingNullDefault(types.BoolNull(), &bFalse, false); !got.IsNull() {
		t.Errorf("boolValuePreservingNullDefault(null, false, false) = %v, want null", got)
	}
	if got := boolValuePreservingNullDefault(types.BoolNull(), &bTrue, false); !got.ValueBool() {
		t.Errorf("boolValuePreservingNullDefault(null, true, false) = %v, want true", got)
	}

	iDef, iCustom := int64(300), int64(0)
	if got := intValuePreservingNullDefault(types.Int64Null(), &iDef, 300); !got.IsNull() {
		t.Errorf("intValuePreservingNullDefault(null, 300, 300) = %v, want null", got)
	}
	if got := intValuePreservingNullDefault(types.Int64Null(), &iCustom, 300); got.ValueInt64() != 0 {
		t.Errorf("intValuePreservingNullDefault(null, 0, 300) = %v, want 0", got)
	}
}
