package contracts_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	business "github.com/AsterLabsHQ/aster-proto/business/insights/v1"
	shared "github.com/AsterLabsHQ/aster-proto/openapi/insights/v1"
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
	headers := http.Request{Header: http.Header{}}
	headers.SetBasicAuth("fixture", "")
	token, err := oauth.NewOAuthApplicationsAPIHTTPClient(client).IssueApplicationAccessToken(t.Context(), &oauth.IssueApplicationAccessTokenRequest{Body: &oauth.IssueApplicationAccessTokenRequest_BodyValue{GrantType: proto.String("client_credentials")}}, kratos.ContentType("application/x-www-form-urlencoded"), kratos.Header(&headers.Header))
	check("POST /oauth/token", err)
	if token.GetExpiresIn() != 900 {
		t.Fatal(fmt.Errorf("unexpected lifetime %d", token.GetExpiresIn()))
	}
}
