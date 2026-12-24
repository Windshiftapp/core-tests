//go:build test

package handlers

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"encoding/xml"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	dsig "github.com/russellhaering/goxmldsig"

	"windshift/internal/auth"
	"windshift/internal/sso"
	"windshift/internal/testutils"
	"windshift/internal/utils"
)

type samlLoginFixture struct {
	handler *SSOHandler
	idp     *saml.IdentityProvider
}

func newSAMLLoginFixture(t *testing.T, db *testutils.TestDB) *samlLoginFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), KeyUsage: x509.KeyUsageDigitalSignature,
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := url.URL{Scheme: "https", Host: "idp.example.com", Path: "/sso"}
	idp := &saml.IdentityProvider{
		Key: key, Certificate: cert, MetadataURL: endpoint, SSOURL: endpoint,
		SignatureMethod: dsig.RSASHA256SignatureMethod,
	}
	manager := auth.NewSessionManagerWithValidationCacheTTL(db.Database, true, false, nil, "test-session-secret", "off", 0)
	t.Cleanup(func() { _ = manager.Close() })
	h := NewSSOHandler(db.Database, manager, nil, nil, nil, "test-secret", "https://windshift.example.com", "", false, utils.NewIPExtractor(false, nil), false, nil)
	p := &sso.SSOProvider{
		Slug: "fixture", Name: "SAML", ProviderType: sso.ProviderTypeSAML, Enabled: true,
		AutoProvisionUsers: true, RequireVerifiedEmail: true, SAMLIdPSSOURL: endpoint.String(),
		SAMLIdPCertificate: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
	}
	if err := h.providerStore.Create(p); err != nil {
		t.Fatal(err)
	}
	return &samlLoginFixture{handler: h, idp: idp}
}

func (f *samlLoginFixture) login(t *testing.T, email string) *saml.IdpAuthnRequest {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/sso/fixture/saml/login?redirect_uri=/items", nil)
	r.SetPathValue("slug", "fixture")
	w := httptest.NewRecorder()
	f.handler.SAMLLogin(w, r)
	location := w.Header().Get("Location")
	if w.Code != http.StatusFound || !strings.HasPrefix(location, f.idp.SSOURL.String()+"?") {
		t.Fatalf("login = %d %s", w.Code, location)
	}
	req, err := saml.NewIdpAuthnRequest(f.idp, httptest.NewRequest(http.MethodGet, location, nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(req.RequestBuffer, &req.Request); err != nil {
		t.Fatal(err)
	}
	if req.RelayState == "" || req.Request.ID == "" {
		t.Fatal("login did not issue RelayState and an AuthnRequest ID")
	}
	req.ServiceProviderMetadata = &saml.EntityDescriptor{EntityID: req.Request.Issuer.Value}
	req.SPSSODescriptor = &saml.SPSSODescriptor{}
	req.ACSEndpoint = &saml.IndexedEndpoint{Binding: saml.HTTPPostBinding, Location: req.Request.AssertionConsumerServiceURL}
	session := &saml.Session{NameID: email, UserEmail: email, CreateTime: req.Now}
	if err := (saml.DefaultAssertionMaker{}).MakeAssertion(req, session); err != nil {
		t.Fatal(err)
	}
	return req
}

func signedSAMLForm(t *testing.T, req *saml.IdpAuthnRequest) saml.IdpAuthnRequestForm {
	t.Helper()
	form, err := req.PostBinding()
	if err != nil {
		t.Fatal(err)
	}
	return form
}

func (f *samlLoginFixture) callback(t *testing.T, form saml.IdpAuthnRequestForm, wantError string) {
	t.Helper()
	data := url.Values{"RelayState": {form.RelayState}, "SAMLResponse": {form.SAMLResponse}}
	r := httptest.NewRequest(http.MethodPost, form.URL, strings.NewReader(data.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", "fixture")
	w := httptest.NewRecorder()
	f.handler.SAMLAssertionConsumerService(w, r)
	want := "/items"
	if wantError != "" {
		want = "/?sso_error=" + url.QueryEscape(wantError)
	}
	if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != want {
		t.Fatalf("callback = %d %q, want 302 %q", w.Code, got, want)
	}
	hasSession := false
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == auth.SessionCookieName && cookie.Value != "" {
			hasSession = true
		}
	}
	if hasSession != (wantError == "") {
		t.Fatalf("session cookie present = %t for redirect %q", hasSession, want)
	}
}

func TestSAMLRequestBindingAndReplay(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	defer db.Close()
	f := newSAMLLoginFixture(t, db)
	const email = "saml@example.com"
	const invalid = "Authentication failed: invalid SAML response"
	first := f.login(t, email)
	signed := signedSAMLForm(t, first)
	f.callback(t, signed, "")
	f.callback(t, signed, "Invalid or expired authentication request. Please try again.")

	t.Run("same signed response with independently issued RelayState", func(t *testing.T) {
		other := f.login(t, "other@example.com")
		replay := signed
		replay.RelayState = other.RelayState
		f.callback(t, replay, invalid)
	})
	for _, id := range []string{"", "different-request"} {
		t.Run("response InResponseTo="+id, func(t *testing.T) {
			req := f.login(t, email)
			req.Request.ID = id
			f.callback(t, signedSAMLForm(t, req), invalid)
		})
		t.Run("assertion InResponseTo="+id, func(t *testing.T) {
			req := f.login(t, email)
			req.Assertion.Subject.SubjectConfirmations[0].SubjectConfirmationData.InResponseTo = id
			f.callback(t, signedSAMLForm(t, req), invalid)
		})
	}
	t.Run("repeated assertion ID on a new matching request", func(t *testing.T) {
		req := f.login(t, email)
		req.Assertion.ID = first.Assertion.ID
		f.callback(t, signedSAMLForm(t, req), invalid)
	})
	t.Run("empty assertion ID", func(t *testing.T) {
		req := f.login(t, email)
		req.Assertion.ID = ""
		f.callback(t, signedSAMLForm(t, req), invalid)
	})
	var sessions int
	if err := db.QueryRow("SELECT COUNT(*) FROM user_sessions").Scan(&sessions); err != nil || sessions != 1 {
		t.Fatalf("sessions = %d, want only the initial session; err = %v", sessions, err)
	}
}
