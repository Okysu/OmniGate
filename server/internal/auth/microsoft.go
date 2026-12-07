package auth

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/coreos/go-oidc/v3/oidc"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
)

const (
	microsoftHost           = "https://login.microsoftonline.com"
	microsoftCommon         = microsoftHost + "/common/v2.0"
	microsoftIssuerTemplate = microsoftHost + "/{tenantid}/v2.0"
)

func (o *oidcProvider) verifyMicrosoftToken(ctx context.Context, raw string) (*oidc.IDToken, error) {
	token, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		return nil, err
	}
	// Unverified fields only select a candidate issuer and key. The key source
	// is fixed, and the verifier checks the signed token against that issuer.
	var claims struct {
		Tenant string `json:"tid"`
	}
	if err := token.UnsafeClaimsWithoutVerification(&claims); err != nil {
		return nil, err
	}
	tenant, err := uuid.Parse(claims.Tenant)
	if err != nil || tenant.String() != claims.Tenant || len(token.Headers) != 1 || token.Headers[0].KeyID == "" {
		return nil, errors.New("missing or invalid Microsoft tenant or signing key ID")
	}
	issuer := microsoftHost + "/" + claims.Tenant + "/v2.0"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, microsoftHost+"/common/discovery/v2.0/keys", nil)
	if err != nil {
		return nil, err
	}
	resp, err := o.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching Microsoft signing keys: status %d", resp.StatusCode)
	}
	var keys struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&keys); err != nil {
		return nil, err
	}
	var trusted oidc.StaticKeySet
	for _, data := range keys.Keys {
		var meta struct {
			ID     string `json:"kid"`
			Issuer string `json:"issuer"`
		}
		if err := json.Unmarshal(data, &meta); err != nil {
			return nil, err
		}
		if meta.ID != token.Headers[0].KeyID || (meta.Issuer != issuer && meta.Issuer != microsoftIssuerTemplate) {
			continue
		}
		var key jose.JSONWebKey
		if err := json.Unmarshal(data, &key); err != nil {
			return nil, err
		}
		if pub, ok := key.Key.(*rsa.PublicKey); ok && key.Use == "sig" && (key.Algorithm == "" || key.Algorithm == "RS256") {
			trusted.PublicKeys = append(trusted.PublicKeys, pub)
		}
	}
	return oidc.NewVerifier(issuer, &trusted, &oidc.Config{ClientID: o.cfg.ClientID}).Verify(ctx, raw)
}
