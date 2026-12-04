package oauth

import (
	"net/http"

	"github.com/devforth/exceptic/internal/server"

	"github.com/devforth/exceptic/internal/platform/config"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

func (authorization *Server) protectedResourceMetadata(w http.ResponseWriter, r *http.Request) {
	name := authorization.Name

	if name == "" {
		name = config.DefaultAppName
	}

	server.WriteJSON(w, http.StatusOK, oauthex.ProtectedResourceMetadata{
		Resource: authorization.ResourceURL(r), ResourceName: name,
		AuthorizationServers: []string{authorization.Issuer(r)}, BearerMethodsSupported: []string{"header"},
	})
}

func (authorization *Server) authorizationServerMetadata(w http.ResponseWriter, r *http.Request) {
	server.WriteJSON(w, http.StatusOK, struct {
		oauthex.AuthServerMeta
		// OpenID Connect discovery requires these, and some agents validate
		// the document against it. No ID tokens are issued: the key set is empty.
		SubjectTypes   []string `json:"subject_types_supported"`
		SigningMethods []string `json:"id_token_signing_alg_values_supported"`
	}{
		AuthServerMeta: oauthex.AuthServerMeta{
			Issuer: authorization.Issuer(r), AuthorizationEndpoint: authorization.URL(r, AuthorizePath),
			TokenEndpoint: authorization.URL(r, TokenPath), RegistrationEndpoint: authorization.URL(r, RegisterPath),
			JWKSURI: authorization.URL(r, jwksPath), ClientIDMetadataDocumentSupported: true,
			ResponseTypesSupported: []string{"code"}, GrantTypesSupported: []string{"authorization_code", "refresh_token"},
			CodeChallengeMethodsSupported: []string{"S256"}, TokenEndpointAuthMethodsSupported: []string{"none"},
			AuthorizationResponseIssParameterSupported: true,
		},
		SubjectTypes: []string{"public"}, SigningMethods: []string{"RS256"},
	})
}

func (authorization *Server) jwks(w http.ResponseWriter, _ *http.Request) {
	server.WriteJSON(w, http.StatusOK, map[string]any{"keys": []any{}})
}
