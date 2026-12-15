// Run with go run ./examples/biz. No live credential or remote service needed.
package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	biz "github.com/AsterLabsHQ/aster-proto/api-biz-go-sdk"
	search "github.com/AsterLabsHQ/aster-proto/api-biz-go-sdk/insights/v1"
)

func main() {
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/open/v1/me/recent-items" || r.Header.Get("Authorization") != "Bearer fixture" {
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `{"items":[]}`)
	}))
	defer gateway.Close()
	client, err := biz.NewClient(gateway.URL, biz.Config{})
	if err != nil {
		panic(err)
	}
	defer client.Close()
	reply, err := client.ListRecentSearchItems(context.Background(), &search.ListRecentSearchItemsRequest{}, biz.Bearer("fixture"))
	if err != nil {
		panic(err)
	}
	fmt.Println("recent items", len(reply.GetItems()))
}
