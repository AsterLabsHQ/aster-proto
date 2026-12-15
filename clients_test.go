package contracts_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	oldbase "github.com/AsterLabsHQ/aster-proto/business/common/v1"
	business "github.com/AsterLabsHQ/aster-proto/business/insights/v1"
	shared "github.com/AsterLabsHQ/aster-proto/common/insights/v1"
	base "github.com/AsterLabsHQ/aster-proto/common/v1"
	openbase "github.com/AsterLabsHQ/aster-proto/openapi/common/v1"
	legacy "github.com/AsterLabsHQ/aster-proto/openapi/insights/v1"
	oauth "github.com/AsterLabsHQ/aster-proto/openapi/oauth/v1"
	kratos "github.com/go-kratos/kratos/v3/transport/http"
	"google.golang.org/protobuf/proto"
)

// Compile and exercise all three clients in one process and one type registry.
func TestClients(t *testing.T) {
	seen := make(chan string, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Method + " " + r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/oauth/token" {
			id, _, ok := r.BasicAuth()
			if !ok || id != "fixture" || r.PostFormValue("grant_type") != "client_credentials" {
				t.Error("expected Basic + form")
			}
			io.WriteString(w, `{"token_type":"Bearer","expires_in":900}`)
			return
		}
		io.WriteString(w, "{}")
	}))
	defer srv.Close()
	client, err := kratos.NewClient(t.Context(), kratos.WithEndpoint(srv.URL), kratos.WithRequestEncoder(func(ctx context.Context, media string, v any) ([]byte, error) {
		if body, ok := v.(*oauth.IssueApplicationAccessTokenRequest_BodyValue); ok {
			return []byte(url.Values{"grant_type": {body.GetGrantType()}}.Encode()), nil
		}
		return kratos.DefaultRequestEncoder(ctx, media, v)
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	check := func(want string, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if got := <-seen; got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
	_, err = business.NewBusinessSearchAPIHTTPClient(client).ListRecentSearchItems(t.Context(), &business.ListRecentSearchItemsRequest{})
	check("GET /open/v1/me/recent-items", err)
	_, err = shared.NewSearchAPIHTTPClient(client).SuggestSearch(t.Context(), &shared.SuggestSearchRequest{Q: proto.String("demo")})
	check("GET /open/v1/search:suggest?q=demo", err)
	var oldRequest *legacy.SuggestSearchRequest = &business.SuggestSearchRequest{Q: proto.String("legacy")}
	var newClient shared.SearchAPIHTTPClient = legacy.NewSearchAPIHTTPClient(client)
	_, err = newClient.SuggestSearch(t.Context(), oldRequest)
	check("GET /open/v1/search:suggest?q=legacy", err)
	_, err = business.NewSearchAPIHTTPClient(client).SuggestSearch(t.Context(), &shared.SuggestSearchRequest{Q: proto.String("business")})
	check("GET /open/v1/search:suggest?q=business", err)
	headers := http.Request{Header: http.Header{}}
	headers.SetBasicAuth("fixture", "")
	token, err := oauth.NewOAuthApplicationsAPIHTTPClient(client).IssueApplicationAccessToken(t.Context(), &oauth.IssueApplicationAccessTokenRequest{Body: &oauth.IssueApplicationAccessTokenRequest_BodyValue{GrantType: proto.String("client_credentials")}}, kratos.ContentType("application/x-www-form-urlencoded"), kratos.Header(&headers.Header))
	check("POST /oauth/token", err)
	if token.GetExpiresIn() != 900 {
		t.Fatal(fmt.Errorf("unexpected lifetime %d", token.GetExpiresIn()))
	}
}

// Public imports must forward to a single type, including the old error payload.
func TestSharedTypes(t *testing.T) {
	var old *oldbase.OAuthErrorPayload = &base.OAuthErrorPayload{Error: proto.String("invalid_request")}
	wire, err := proto.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	var decoded openbase.OAuthErrorPayload
	if err := proto.Unmarshal(wire, &decoded); err != nil || !proto.Equal(old, &decoded) {
		t.Fatalf("error payload failed round trip: %v", err)
	}
	if base.E_Operation != openbase.E_Operation || legacy.OperationSearchAPISuggestSearch != "/aster.insights.v1.SearchAPI/SuggestSearch" ||
		business.OperationBusinessSearchAPIListRecentSearchItems != "/aster.insights.v1.SearchAPI/ListRecentSearchItems" ||
		oauth.OperationOAuthApplicationsAPIIssueApplicationAccessToken != "/aster.identity.v1.ApplicationsAPI/IssueApplicationAccessToken" {
		t.Fatal("option identity or HTTP operation changed")
	}
}
