package provider

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestFirewallRuleFloatingLifecycle(t *testing.T) {
	mock := &firewallRuleMock{}
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()
	const addr = "pfsense_firewall_rule.transit"
	const floating = `
 floating = true
 direction = "out"
 quick = true`
	config := func(descr, mode string) string {
		return fmt.Sprintf(`
provider "pfsense" {
 url = %q
 api_key = "test-key"
}
resource "pfsense_firewall_rule" "transit" {
 interface = ["opt19"]
 type = "pass"
 descr = %q
 ipprotocol = "inet"
 protocol = "tcp"
 source = "any"
 destination = "any"
 statetype = "none"
 tcp_flags_any = true
 %s
}`, srv.URL, descr, mode)
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("transit", floating), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(addr, "floating", "true"),
				resource.TestCheckResourceAttr(addr, "tracker", "1760000001"),
				resource.TestCheckResourceAttr(addr, "direction", "out"),
				resource.TestCheckResourceAttr(addr, "quick", "true"),
			)},
			{Config: config("renamed", floating), Check: resource.TestCheckResourceAttr(addr, "tracker", "1760000001")},
			{Config: config("renamed", ""), Check: resource.TestCheckResourceAttr(addr, "tracker", "1760000002")},
			{Config: config("renamed", "floating = false"), Check: resource.TestCheckResourceAttr(addr, "tracker", "1760000002")},
		},
	})
}
