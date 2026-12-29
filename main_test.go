package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JenswBE/cert-manager-webhook-desec/desec"
	acmetest "github.com/cert-manager/cert-manager/test/acme"
	"github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
)

func TestRunsSuite(t *testing.T) {
	// Given
	rrsets := make(desec.RRSets, 0)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Token dummy", r.Header.Get("Authorization"))
		assert.Equal(t, "application/json", r.Header.Get("Accept"))
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		switch r.URL.Path {
		case "/domains/":
			assert.Equal(t, "GET", r.Method)
			_, err := w.Write([]byte(`[{"name": "example.com", "minimum_ttl": 60}]`))
			assert.NoError(t, err)
		case "/domains/example.com/rrsets/":
			switch r.Method {
			case "GET":
				body, err := json.Marshal(rrsets)
				assert.NoError(t, err)
				_, err = w.Write(body)
				assert.NoError(t, err)
			case "PUT":
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.NoError(t, json.Unmarshal(body, &rrsets))
				w.WriteHeader(200)
				_, err = w.Write(body)
				assert.NoError(t, err)
			default:
				t.Fail()
			}
		default:
			t.Fail()
		}
	}))
	defer server.Close()

	// The cert-manager fixture resolves TXT records via real DNS, so answer from the fake rrsets.
	dnsConn, err := net.ListenPacket("udp", "127.0.0.1:0")
	assert.NoError(t, err)
	dnsServer := &dns.Server{PacketConn: dnsConn, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		resp := new(dns.Msg)
		resp.SetReply(r)
		for _, rrset := range rrsets {
			for _, record := range rrset.Records {
				if r.Question[0].Qtype == dns.TypeTXT && rrset.Type == "TXT" {
					resp.Answer = append(resp.Answer, &dns.TXT{
						Hdr: dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeTXT, Class: dns.ClassINET},
						Txt: []string{strings.Trim(record, `"`)},
					})
				}
			}
		}
		assert.NoError(t, w.WriteMsg(resp))
	})}
	go func() { assert.NoError(t, dnsServer.ActivateAndServe()) }()
	defer func() { assert.NoError(t, dnsServer.Shutdown()) }()

	fixture := acmetest.NewFixture(
		&deSECDNSProviderSolver{BaseUrl: server.URL},
		acmetest.SetResolvedZone("example.com."),
		acmetest.SetAllowAmbientCredentials(false),
		acmetest.SetDNSServer(dnsConn.LocalAddr().String()),
		acmetest.SetUseAuthoritative(false),
		acmetest.SetManifestPath("testdata/desec"),
	)
	// need to uncomment and  RunConformance delete runBasic and runExtended once https://github.com/cert-manager/cert-manager/pull/4835 is merged
	// fixture.RunConformance(t)
	fixture.RunBasic(t)
	fixture.RunExtended(t)
}
