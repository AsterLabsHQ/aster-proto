package contracts_test

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	biz "github.com/AsterLabsHQ/aster-proto/api-biz-go-sdk"
	account "github.com/AsterLabsHQ/aster-proto/api-biz-go-sdk/identity/v1"
	business "github.com/AsterLabsHQ/aster-proto/api-biz-go-sdk/insights/v1"
	open "github.com/AsterLabsHQ/aster-proto/api-open-go-sdk"
	base "github.com/AsterLabsHQ/aster-proto/api-open-go-sdk/common/v1"
	identity "github.com/AsterLabsHQ/aster-proto/api-open-go-sdk/identity/v1"
	search "github.com/AsterLabsHQ/aster-proto/api-open-go-sdk/insights/v1"
	plan "github.com/AsterLabsHQ/aster-proto/api-open-go-sdk/planning/v1"
	work "github.com/AsterLabsHQ/aster-proto/api-open-go-sdk/workitem/v1"
	"google.golang.org/protobuf/proto"
)

func TestSDKValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("invalid request reached HTTP") }))
	defer srv.Close()
	c, err := open.NewClient(srv.URL, open.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	valid := &search.SuggestSearchRequest{Q: proto.String(strings.Repeat("查", 200))}
	if err := valid.ValidateAll(); err != nil {
		t.Fatal(err)
	}
	var shared *business.SuggestSearchRequest = valid
	shared.Q = proto.String(strings.Repeat("查", 201))
	if business.ValidateSuggestSearchRequest(shared) == nil || search.ValidateSuggestSearchRequest(valid) == nil {
		t.Fatal("shared maxLength")
	}
	if _, err := c.SuggestSearch(t.Context(), valid, open.Bearer("a")); err == nil {
		t.Fatal("invalid query accepted")
	}
	if _, err := c.GlobalSearch(t.Context(), nil, open.Bearer("a")); err == nil {
		t.Fatal("nil request accepted")
	}
	req := &search.GlobalSearchRequest{Body: &search.GlobalSearchInput{Query: proto.String(""), Limit: proto.Int64(101)}}
	err = req.ValidateAll()
	if err == nil || !strings.Contains(err.Error(), "minLength") || !strings.Contains(err.Error(), "maximum") {
		t.Fatalf("validation failed: %v", err)
	}
	if _, err := c.GlobalSearch(t.Context(), req, open.Bearer("a")); err == nil {
		t.Fatal("invalid JSON accepted")
	}
	if _, err := c.IssueApplicationAccessToken(t.Context(), &identity.IssueApplicationAccessTokenRequest{Body: &identity.IssueApplicationAccessTokenRequest_BodyValue{GrantType: proto.String("password")}}, open.Basic("demo", "demo")); err == nil {
		t.Fatal("grant_type not checked")
	}
	if _, err := c.CheckHealth(t.Context(), &identity.CheckHealthRequest{}, open.Bearer("a")); err == nil {
		t.Fatal("bearer leaked to anonymous operation")
	}
	if _, err := c.ListRecords(t.Context(), &work.ListRecordsRequest{ProjectId: proto.String("../x")}, open.Bearer("a")); err == nil {
		t.Fatal("invalid project id accepted")
	}
	if _, err := c.ListRecords(t.Context(), &work.ListRecordsRequest{ProjectId: proto.String("p")}, open.Basic("a", "b")); err == nil {
		t.Fatal("Basic leaked to bearer operation")
	}
	if _, err := c.CreateRecordImport(t.Context(), &work.CreateRecordImportRequest{}, open.Bearer("a")); err == nil {
		t.Fatal("missing body")
	}
}

func TestSDKTransport(t *testing.T) {
	const record = "00000000-0000-7000-8000-000000000001"
	const task = "00000000-0000-7000-8000-000000000002"
	ctx := t.Context()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		check := func(ok bool) {
			t.Helper()
			if !ok {
				t.Errorf("wrong request for %s %s", r.Method, r.URL.Path)
			}
		}
		bearer := func() { check(r.Header.Get("Authorization") == "Bearer installation" && r.Header.Get("Cookie") == "") }
		switch r.Method + " " + r.URL.Path {
		case "GET /open/v1/projects/p/records":
			bearer()
			check(r.URL.RawQuery == "hasNewWorkflowVersion=false&limit=3&search=%E6%90%9C%2B%26&sort=created_desc&typeId=a&typeId=b")
			io.WriteString(w, `{"items":[],"configRevision":9007199254740993,"nextCursor":"xyz"}`)
		case "POST /open/v1/search":
			bearer()
			data, _ := io.ReadAll(r.Body)
			check(r.Header.Get("Content-Type") == "application/json" && string(data) == `{"categories":["projects"],"includeArchived":false,"limit":5,"query":"demo"}`)
			io.WriteString(w, `{"groups":[{"category":"projects","items":[],"total":1}]}`)
		case "POST /oauth/token":
			id, secret, ok := r.BasicAuth()
			check(ok && id == "demo" && secret == "fixture" && r.Header.Get("Content-Type") == "application/x-www-form-urlencoded")
			check(r.PostFormValue("grant_type") == "client_credentials" && r.PostFormValue("scope") == "projects:read work_items:read")
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"invalid_client","error_description":"fixture"}`)
		case "GET /open/v1/account":
			check(r.Header.Get("Accept") == "text/html")
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<title>Account</title>")
		case "PUT /open/v1/projects/p/records/" + record + "/tasks/" + task + "/node":
			bearer()
			data, _ := io.ReadAll(r.Body)
			check(bytes.Contains(data, []byte(`"nodeId":null`)))
			io.WriteString(w, `{"taskId":"`+task+`"}`)
		case "GET /open/v1/me":
			bearer()
			io.WriteString(w, `{"kind":"application","applicationId":"client","installationId":"inst","tenantId":"t","name":"demo","scopes":["projects:read"]}`)
		case "GET /open/v1/search:suggest":
			bearer()
			w.Header().Set("X-Request-ID", "req")
			w.WriteHeader(403)
			io.WriteString(w, `{"code":"forbidden","message":"fixture","requestId":"req","details":{"n":1}}`)
		case "GET /open/v1/auth/enter":
			w.Header().Set("Location", "/must-not-follow")
			w.Header().Set("Set-Cookie", "__Host-ones_sign_in=browser; Secure; Path=/")
			w.WriteHeader(303)
		case "DELETE /open/v1/account/session":
			check(r.URL.RawQuery == "" && r.Header.Get("X-CSRF-Token") == "csrf" && r.Header.Get("Cookie") == "__Host-ones_account_session=fixture")
			w.WriteHeader(204)
		case "POST /open/v1/projects/p/file-uploads":
			bearer()
			data, _ := io.ReadAll(r.Body)
			check(r.URL.RawQuery == "" && r.Header.Get("Idempotency-Key") == "once" && bytes.Contains(data, []byte(`"sizeBytes":512`)))
			w.WriteHeader(202)
			io.WriteString(w, `{"state":"opening"}`)
		case "POST /open/v1/projects/p/record-imports":
			bearer()
			file, header, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			defer file.Close()
			data, _ := io.ReadAll(file)
			check(header.Filename == "import.csv" && string(data) == "a,b\n" && r.FormValue("format") == "csv" && r.FormValue("typeId") == "t")
			w.WriteHeader(201)
			io.WriteString(w, `{"fileFormat":"csv","headerRows":1}`)
		case "GET /open/v1/projects/p/record-import-template":
			bearer()
			check(r.URL.RawQuery == "format=csv&typeId=t")
			w.Header().Set("Content-Type", "text/csv")
			io.WriteString(w, "a,b\n")
		case "GET /open/v1/openapi.yaml":
			w.Header().Set("Content-Type", "application/yaml")
			io.WriteString(w, "openapi: 3.1.0")
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, err := open.NewClient(srv.URL, open.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	b, err := biz.NewClient(srv.URL, biz.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	token := open.Bearer("installation")
	html, err := b.GetAccountCenter(ctx, &account.GetAccountCenterRequest{})
	if err != nil || html.GetContentType() != "text/html" || string(html.GetData()) != "<title>Account</title>" {
		t.Fatalf("HTML: %v", err)
	}
	binding, err := c.SetRecordTaskNode(ctx, &plan.SetRecordTaskNodeRequest{
		ProjectId: proto.String("p"), RecordId: proto.String(record), TaskId: proto.String(task),
		Body: &plan.SetRecordTaskNodeInput{
			BindingRevision: proto.String(strings.Repeat("0", 64)),
			NodeId:          &plan.SetRecordTaskNodeInput_NodeIdValue{Variant: &plan.SetRecordTaskNodeInput_NodeIdValue_Null{}},
		},
	}, token)
	if err != nil || binding.GetTaskId() != task {
		t.Fatalf("null: %v", err)
	}
	page, err := c.ListRecords(ctx, &work.ListRecordsRequest{ProjectId: proto.String("p"), TypeId: []*base.Id{{Value: proto.String("a")}, {Value: proto.String("b")}}, HasNewWorkflowVersion: proto.Bool(false), Search: proto.String("搜+&"), Sort: &base.RecordQuerySort{Value: base.RecordQuerySort_VALUE_CREATED_DESC.Enum()}, Limit: proto.Int64(3)}, token)
	if err != nil || page.GetConfigRevision() != 9007199254740993 || page.GetNextCursor() != "xyz" {
		t.Fatalf("page: %v", err)
	}
	result, err := c.GlobalSearch(ctx, &search.GlobalSearchRequest{Body: &search.GlobalSearchInput{Query: proto.String("demo"), Limit: proto.Int64(5), IncludeArchived: proto.Bool(false), Categories: []*search.SearchCategory{{Value: search.SearchCategory_VALUE_PROJECTS.Enum()}}}}, token)
	if err != nil || len(result.GetGroups()) != 1 || result.Groups[0].Category.GetValue() != search.SearchCategory_VALUE_PROJECTS {
		t.Fatalf("search: %v", err)
	}
	me, err := c.GetCurrentMember(ctx, &identity.GetCurrentMemberRequest{}, token)
	if err != nil || me.GetApplicationIdentity().GetInstallationId() != "inst" {
		t.Fatalf("application identity: %v", err)
	}
	var failure *open.HTTPError
	_, err = c.IssueApplicationAccessToken(ctx, &identity.IssueApplicationAccessTokenRequest{Body: &identity.IssueApplicationAccessTokenRequest_BodyValue{GrantType: proto.String("client_credentials"), Scope: proto.String("projects:read work_items:read")}}, open.Basic("demo", "fixture"))
	if !errors.As(err, &failure) || failure.Status != 401 || failure.OAuth.GetError() != "invalid_client" || strings.Contains(err.Error(), "fixture") {
		t.Fatalf("OAuth error: %v", err)
	}
	_, err = c.SuggestSearch(ctx, &search.SuggestSearchRequest{}, token)
	if !errors.As(err, &failure) || failure.Status != 403 || failure.Detail.GetCode() != "forbidden" || failure.Header.Get("X-Request-ID") != "req" {
		t.Fatalf("API error: %v", err)
	}
	var headers http.Header
	_, err = b.StartOrganizationSignIn(ctx, &account.StartOrganizationSignInRequest{}, biz.ResponseHeader(&headers))
	if err != nil || headers.Get("Location") != "/must-not-follow" || headers.Get("Set-Cookie") == "" {
		t.Fatalf("redirect: %v", err)
	}
	_, err = b.DeleteAccountSession(ctx, &account.DeleteAccountSessionRequest{XCSRFToken: proto.String("csrf")}, biz.Session(&http.Cookie{Name: "__Host-ones_account_session", Value: "fixture"}, "csrf"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.CreateFileUpload(ctx, &work.CreateFileUploadRequest{ProjectId: proto.String("p"), IdempotencyKey: proto.String("once"), Body: &work.FileUploadInput{FileName: proto.String("f"), SizeBytes: proto.Int64(512), Sha256: proto.String(strings.Repeat("a", 64))}}, token)
	if err != nil {
		t.Fatal(err)
	}
	session, err := c.CreateRecordImport(ctx, &work.CreateRecordImportRequest{ProjectId: proto.String("p"), Body: &work.CreateRecordImportRequest_BodyValue{TypeId: proto.String("t"), Format: work.CreateRecordImportRequest_BodyValue_FORMAT_CSV.Enum(), File: []byte("a,b\n")}}, token)
	if err != nil || session.GetHeaderRows() != 1 {
		t.Fatalf("multipart: %v", err)
	}
	csv, err := c.DownloadRecordImportTemplate(ctx, &work.DownloadRecordImportTemplateRequest{ProjectId: proto.String("p"), TypeId: proto.String("t"), Format: work.DownloadRecordImportTemplateRequest_FORMAT_CSV.Enum()}, token)
	if err != nil || string(csv.GetData()) != "a,b\n" || csv.GetContentType() != "text/csv" {
		t.Fatalf("attachment: %v", err)
	}
	yaml, err := b.GetOpenAPI(ctx, &account.GetOpenAPIRequest{})
	if err != nil || string(yaml.GetData()) != "openapi: 3.1.0" {
		t.Fatalf("YAML: %v", err)
	}
}
