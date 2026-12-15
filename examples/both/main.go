// Both SDKs, old imports and common use one request type and descriptor.
package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	biz "github.com/AsterLabsHQ/aster-proto/api-biz-go-sdk"
	bizsearch "github.com/AsterLabsHQ/aster-proto/api-biz-go-sdk/insights/v1"
	open "github.com/AsterLabsHQ/aster-proto/api-open-go-sdk"
	opensearch "github.com/AsterLabsHQ/aster-proto/api-open-go-sdk/insights/v1"
	legacybiz "github.com/AsterLabsHQ/aster-proto/business/insights/v1"
	common "github.com/AsterLabsHQ/aster-proto/common/insights/v1"
	legacyopen "github.com/AsterLabsHQ/aster-proto/openapi/insights/v1"
	"google.golang.org/protobuf/proto"
)

func main() {
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/open/v1/search:suggest?q=Go%2BSDK" {
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `{"groups":[]}`)
	}))
	defer gateway.Close()
	b, err := biz.NewClient(gateway.URL, biz.Config{})
	if err != nil {
		panic(err)
	}
	defer b.Close()
	o, err := open.NewClient(gateway.URL, open.Config{})
	if err != nil {
		panic(err)
	}
	defer o.Close()
	var req *common.SuggestSearchRequest = &legacyopen.SuggestSearchRequest{Q: proto.String("Go+SDK")}
	var first *bizsearch.SuggestSearchRequest = req
	var second *opensearch.SuggestSearchRequest = first
	var old *legacybiz.SuggestSearchRequest = second
	if _, err := b.SuggestSearch(context.Background(), first, biz.Bearer("member")); err != nil {
		panic(err)
	}
	if _, err := o.SuggestSearch(context.Background(), old, open.Bearer("installation")); err != nil {
		panic(err)
	}
	fmt.Println(req.ProtoReflect().Descriptor().FullName())
}
