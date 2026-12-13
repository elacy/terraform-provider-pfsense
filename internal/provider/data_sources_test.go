package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestSystemCAsAndCertificatesDataSources(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == systemCAPlural && r.Method == http.MethodGet:
			writeEnvelope(w, 200, []map[string]any{
				{
					"id":    0,
					"descr": "internal-ca",
					"refid": "ca-ref-1",
					"trust": true,
					"crt":   "-----BEGIN CERTIFICATE-----\nFAKECA\n-----END CERTIFICATE-----\n",
				},
			})
		case r.URL.Path == systemCertificatePlural && r.Method == http.MethodGet:
			writeEnvelope(w, 200, []map[string]any{
				{
					"id":          0,
					"descr":       "freeradius-server",
					"refid":       "cert-ref-1",
					"caref":       "ca-ref-1",
					"type":        "server",
					"valid_until": "2035-10-10",
				},
			})
		default:
			writeEnvelope(w, 404, nil)
		}
	}))
	defer srv.Close()

	cfg := fmt.Sprintf(`
provider "pfsense" {
  url             = %q
  api_key         = "test-key"
  skip_tls_verify = true
}

data "pfsense_system_cas" "all" {}
data "pfsense_system_certificates" "all" {}

data "pfsense_system_ca" "internal" {
  descr = "internal-ca"
}

data "pfsense_system_certificate" "radius" {
  descr = "freeradius-server"
}
`, srv.URL)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.pfsense_system_cas.all", "cas.#", "1"),
					resource.TestCheckResourceAttr("data.pfsense_system_cas.all", "cas.0.descr", "internal-ca"),
					resource.TestCheckResourceAttr("data.pfsense_system_cas.all", "cas.0.refid", "ca-ref-1"),
					resource.TestCheckResourceAttr("data.pfsense_system_cas.all", "cas.0.trust", "true"),
					resource.TestCheckResourceAttr("data.pfsense_system_cas.all", "cas.0.crt", "-----BEGIN CERTIFICATE-----\nFAKECA\n-----END CERTIFICATE-----\n"),
					resource.TestCheckResourceAttr("data.pfsense_system_certificates.all", "certificates.#", "1"),
					resource.TestCheckResourceAttr("data.pfsense_system_certificates.all", "certificates.0.refid", "cert-ref-1"),
					resource.TestCheckResourceAttr("data.pfsense_system_certificates.all", "certificates.0.caref", "ca-ref-1"),
					resource.TestCheckResourceAttr("data.pfsense_system_certificates.all", "certificates.0.type", "server"),
					resource.TestCheckResourceAttr("data.pfsense_system_ca.internal", "refid", "ca-ref-1"),
					resource.TestCheckResourceAttr("data.pfsense_system_ca.internal", "crt", "-----BEGIN CERTIFICATE-----\nFAKECA\n-----END CERTIFICATE-----\n"),
					resource.TestCheckResourceAttr("data.pfsense_system_certificate.radius", "refid", "cert-ref-1"),
					resource.TestCheckResourceAttr("data.pfsense_system_certificate.radius", "caref", "ca-ref-1"),
					resource.TestCheckResourceAttr("data.pfsense_system_certificate.radius", "type", "server"),
				),
			},
		},
	})
}

func TestSystemCertificateGeneratedResource(t *testing.T) {
	var mu sync.Mutex
	var certs []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()

		switch {
		case r.URL.Path == systemCertificateGeneratePath && r.Method == http.MethodPost:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeEnvelope(w, 400, nil)
				return
			}
			rec := map[string]any{
				"id":          len(certs),
				"refid":       "gen-cert-1",
				"descr":       body["descr"],
				"caref":       body["caref"],
				"type":        body["type"],
				"crt":         "-----BEGIN CERTIFICATE-----\nGENERATED\n-----END CERTIFICATE-----\n",
				"valid_from":  "2026-12-12",
				"valid_until": "2031-12-11",
			}
			certs = append(certs, rec)
			writeEnvelope(w, 200, rec)

		case r.URL.Path == systemCertificatePlural && r.Method == http.MethodGet:
			refid := r.URL.Query().Get("refid__exact")
			out := []map[string]any{}
			for i, c := range certs {
				if refid != "" && c["refid"] != refid {
					continue
				}
				cp := map[string]any{"id": i}
				for k, v := range c {
					cp[k] = v
				}
				out = append(out, cp)
			}
			writeEnvelope(w, 200, out)

		case r.URL.Path == systemCertificateSingular && r.Method == http.MethodDelete:
			idx := int(mustFloat(r.URL.Query().Get("id")))
			if idx < 0 || idx >= len(certs) {
				writeEnvelope(w, 404, nil)
				return
			}
			certs = append(certs[:idx], certs[idx+1:]...)
			writeEnvelope(w, 200, nil)

		default:
			writeEnvelope(w, 404, nil)
		}
	}))
	defer srv.Close()

	cfg := fmt.Sprintf(`
provider "pfsense" {
  url             = %q
  api_key         = "test-key"
  skip_tls_verify = true
}

resource "pfsense_system_certificate_generated" "vpn" {
  descr           = "Homecloud OpenVPN Server"
  caref           = "ca-ref-1"
  type            = "server"
  keytype         = "RSA"
  keylen          = 2048
  digest_alg      = "sha256"
  lifetime        = 1825
  dn_commonname   = "vpn.example.com"
  dn_organization = "homecloud"
  dn_dns_sans     = ["vpn.example.com"]
}
`, srv.URL)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pfsense_system_certificate_generated.vpn", "refid", "gen-cert-1"),
					resource.TestCheckResourceAttr("pfsense_system_certificate_generated.vpn", "descr", "Homecloud OpenVPN Server"),
					resource.TestCheckResourceAttr("pfsense_system_certificate_generated.vpn", "caref", "ca-ref-1"),
					resource.TestCheckResourceAttr("pfsense_system_certificate_generated.vpn", "type", "server"),
					resource.TestCheckResourceAttr("pfsense_system_certificate_generated.vpn", "valid_until", "2031-12-11"),
				),
			},
		},
	})
}
