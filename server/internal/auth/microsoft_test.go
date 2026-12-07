package auth

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"omnigate/internal/config"
)

type microsoftTransport func(*http.Request) (*http.Response, error)

func (f microsoftTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMicrosoftLogin(t *testing.T) {
	const org = "11111111-2222-3333-4444-555555555555"
	const personal = "9188040d-6c67-4c5b-b112-36a304b66dad"
	const callback = "https://gateway.example/api/auth/microsoft/callback"
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "ms-key"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, tid, keyIssuer string
		wantOK               bool
	}{
		{"work", org, microsoftIssuerTemplate, true},
		{"personal", personal, microsoftHost + "/" + personal + "/v2.0", true},
		{"wrong key tenant", org, microsoftHost + "/" + personal + "/v2.0", false},
		{"missing key issuer", org, "", false},
		{"wrong issuer", org, microsoftIssuerTemplate, false},
		{"wrong audience", org, microsoftIssuerTemplate, false},
		{"wrong nonce", org, microsoftIssuerTemplate, false},
		{"expired", org, microsoftIssuerTemplate, false},
		{"invalid tenant", "invalid", microsoftIssuerTemplate, false},
		{"empty subject", org, microsoftIssuerTemplate, false},
		{"wrong signature", org, microsoftIssuerTemplate, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := map[string]any{"tid": tc.tid, "iss": microsoftHost + "/" + tc.tid + "/v2.0", "aud": "app", "nonce": "nonce",
				"sub": "same-sub", "exp": time.Now().Add(time.Hour).Unix(), "email": "user@example.com", "email_verified": true}
			switch tc.name {
			case "wrong issuer":
				claims["iss"] = microsoftHost + "/" + personal + "/v2.0"
			case "wrong audience":
				claims["aud"] = "another-app"
			case "wrong nonce":
				claims["nonce"] = "other"
			case "empty subject":
				claims["sub"] = ""
			case "expired":
				claims["exp"] = time.Now().Add(-time.Hour).Unix()
			}
			raw, err := jwt.Signed(signer).Claims(claims).Serialize()
			if err != nil {
				t.Fatal(err)
			}
			publicKey := &key.PublicKey
			if tc.name == "wrong signature" {
				other, err := rsa.GenerateKey(rand.Reader, 2048)
				if err != nil {
					t.Fatal(err)
				}
				publicKey = &other.PublicKey
			}
			jwk, err := json.Marshal(jose.JSONWebKey{Key: publicKey, KeyID: "ms-key", Use: "sig"})
			if err != nil {
				t.Fatal(err)
			}
			var entry map[string]any
			if err := json.Unmarshal(jwk, &entry); err != nil {
				t.Fatal(err)
			}
			entry["issuer"] = tc.keyIssuer
			client := &http.Client{Transport: microsoftTransport(func(r *http.Request) (*http.Response, error) {
				var body any
				switch r.URL.String() {
				case microsoftHost + "/common/oauth2/v2.0/token":
					if r.FormValue("code_verifier") != "verifier" || r.FormValue("redirect_uri") != callback {
						t.Fatal("unexpected code exchange")
					}
					body = map[string]string{"access_token": "access", "id_token": raw}
				case microsoftHost + "/common/discovery/v2.0/keys":
					body = map[string]any{"keys": []any{entry}}
				default:
					t.Fatalf("unexpected URL %s", r.URL)
				}
				data, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(data))}, nil
			})}
			p := NewOIDC(config.OIDCProvider{ID: "microsoft", Issuer: microsoftCommon, ClientID: "app", ClientSecret: "test"}, client)
			login, err := p.AuthCodeURL(t.Context(), "state", "nonce", "verifier", callback)
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(login)
			if err != nil || u.Host != "login.microsoftonline.com" || u.Path != "/common/oauth2/v2.0/authorize" || u.Query().Get("nonce") != "nonce" || u.Query().Get("code_challenge_method") != "S256" {
				t.Fatalf("unexpected login URL %s", login)
			}
			ext, err := p.Exchange(t.Context(), "code", "verifier", "nonce", callback)
			if (err == nil) != tc.wantOK {
				t.Fatalf("Exchange error = %v, want success = %v", err, tc.wantOK)
			}
			if tc.wantOK && (ext.Subject != tc.tid+":same-sub" || ext.Provider != "microsoft" || ext.EmailVerified) {
				t.Fatalf("unexpected identity %+v", ext)
			}
		})
	}
}
