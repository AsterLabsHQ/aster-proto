// Run with go run ./examples/open. All credentials are local fixtures.
package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	open "github.com/AsterLabsHQ/aster-proto/api-open-go-sdk"
	identity "github.com/AsterLabsHQ/aster-proto/api-open-go-sdk/identity/v1"
	"google.golang.org/protobuf/proto"
)

func main() {
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, secret, ok := r.BasicAuth()
		if !ok || id != "fixture" || secret != "demo" || r.URL.Path != "/oauth/token" || r.PostFormValue("grant_type") != "client_credentials" {
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `{"access_token":"fixture","token_type":"Bearer","expires_in":900,"scope":"projects:read"}`)
	}))
	defer gateway.Close()
	client, err := open.NewClient(gateway.URL, open.Config{})
	if err != nil {
		panic(err)
	}
	defer client.Close()
	request := &identity.IssueApplicationAccessTokenRequest{Body: &identity.IssueApplicationAccessTokenRequest_BodyValue{GrantType: proto.String("client_credentials"), Scope: proto.String("projects:read")}}
	token, err := client.IssueApplicationAccessToken(context.Background(), request, open.Basic("fixture", "demo"))
	if err != nil {
		panic(err)
	}
	fmt.Println("lifetime in seconds", token.GetExpiresIn())
}
