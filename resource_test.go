package rivergate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	rs "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	api "github.com/rivergate-dev/rivergate-sdk-go"
)

func TestSecretCreateRequestKeepsScopedPayload(t *testing.T) {
	model := resourceModel{
		OrganizationID: types.StringValue("org"),
		ProjectID:      types.StringValue("project"),
		EnvironmentID:  types.StringValue("production"),
		Name:           types.StringValue("database-password"),
		Type:           types.StringValue("opaque"),
		Value:          types.StringValue("sensitive-value"),
	}
	method, endpoint, body, err := model.createRequest("secret")
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || endpoint != "/api/v1/organizations/org/projects/project/environments/production/secrets" {
		t.Fatalf("unexpected request target: %s %s", method, endpoint)
	}
	payload, ok := body.(map[string]any)
	if !ok || payload["value"] != "sensitive-value" || payload["name"] != "database-password" {
		t.Fatalf("unexpected secret request payload: %#v", body)
	}
}

func TestSecretResourceRefreshReadsMetadataOnly(t *testing.T) {
	var requests []string
	client, err := api.NewClient("http://127.0.0.1", "test-token", api.WithHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		if r.URL.Path != "/api/v1/organizations/org/projects/project/environments/prod/secrets/secret-id" {
			return jsonResponse(http.StatusNotFound, `{}`), nil
		}
		return jsonResponse(http.StatusOK, `{"id":"secret-id","name":"database-password","type":"opaque","version":4}`), nil
	})}))
	if err != nil {
		t.Fatal(err)
	}
	resource := &rivergateResource{kind: "secret", client: client}
	result, err := resource.readRemote(context.Background(), resourceModel{
		OrganizationID: types.StringValue("org"), ProjectID: types.StringValue("project"),
		EnvironmentID: types.StringValue("prod"), ID: types.StringValue("secret-id"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 || requests[0] != "GET /api/v1/organizations/org/projects/project/environments/prod/secrets/secret-id" {
		t.Fatalf("metadata refresh made unexpected requests: %#v", requests)
	}
	if _, exists := result["value"]; exists {
		t.Fatal("metadata response unexpectedly contained plaintext")
	}
}

func TestKMSDeleteStartsDelayedRequestAfterDisabling(t *testing.T) {
	var operations []string
	client, err := api.NewClient("http://127.0.0.1", "test-token", api.WithHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		operations = append(operations, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPut {
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["status"] != "disabled" {
				t.Errorf("KMS key must be disabled before destruction: body=%v err=%v", body, err)
			}
			return jsonResponse(http.StatusOK, `{"id":"key-id","status":"disabled"}`), nil
		}
		if r.Method == http.MethodDelete {
			return jsonResponse(http.StatusAccepted, `{"id":"request-id","status":"pending"}`), nil
		}
		return jsonResponse(http.StatusMethodNotAllowed, `{"error":{"code":"unexpected"}}`), nil
	})}))
	if err != nil {
		t.Fatal(err)
	}
	resource := &rivergateResource{kind: "kms_key", client: client}
	model := resourceModel{OrganizationID: types.StringValue("org"), ProjectID: types.StringValue("project"), ID: types.StringValue("key-id"), Status: types.StringValue("active")}
	if err := resource.deleteRemote(context.Background(), model); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"PUT /api/v1/organizations/org/projects/project/kms/keys/key-id",
		"DELETE /api/v1/organizations/org/projects/project/kms/keys/key-id",
	}
	if !reflect.DeepEqual(operations, want) {
		t.Fatalf("unexpected KMS deletion sequence: got %#v, want %#v", operations, want)
	}
}

func TestResourceSchemasOnlyExposeApplicableAttributes(t *testing.T) {
	tests := []struct {
		kind     string
		want     []string
		unwanted []string
	}{
		{kind: "project", want: []string{"organization_id", "slug", "display_name", "description", "id"}, unwanted: []string{"value", "csr_pem", "certificate_pem"}},
		{kind: "environment", want: []string{"organization_id", "project_id", "slug", "display_name", "id"}, unwanted: []string{"environment_id", "value", "csr_pem"}},
		{kind: "secret", want: []string{"organization_id", "project_id", "environment_id", "name", "value", "secret_version"}, unwanted: []string{"csr_pem", "certificate_pem", "active_version"}},
		{kind: "kms_key", want: []string{"organization_id", "project_id", "name", "status", "active_version"}, unwanted: []string{"value", "csr_pem", "certificate_pem"}},
		{kind: "certificate_authority", want: []string{"common_name", "validity_days", "policy_json", "status"}, unwanted: []string{"value", "certificate_pem", "serial_number"}},
		{kind: "certificate", want: []string{"ca_id", "csr_pem", "purpose", "certificate_pem", "serial_number"}, unwanted: []string{"value", "policy_json", "active_version"}},
	}
	for _, test := range tests {
		t.Run(test.kind, func(t *testing.T) {
			attributes := resourceAttributes(test.kind)
			for _, name := range test.want {
				if _, ok := attributes[name]; !ok {
					t.Errorf("expected %q attribute", name)
				}
			}
			for _, name := range test.unwanted {
				if _, ok := attributes[name]; ok {
					t.Errorf("unexpected %q attribute", name)
				}
			}
		})
	}
	secretValue := resourceAttributes("secret")["value"].(rs.StringAttribute)
	if !secretValue.Required || !secretValue.Sensitive {
		t.Fatal("secret plaintext input must be required and marked sensitive")
	}
}

func TestDataSourceSchemasOnlyExposeApplicableAttributes(t *testing.T) {
	secret := dataSourceAttributes("secret")
	for _, name := range []string{"organization_id", "project_id", "environment_id", "resource_id", "name", "include_value", "value", "secret_version"} {
		if _, ok := secret[name]; !ok {
			t.Errorf("secret data source is missing %q", name)
		}
	}
	if _, ok := secret["certificate_pem"]; ok {
		t.Fatal("secret data source exposes certificate-only output")
	}
	secretValue := dataSourceAttributes("secret_value")
	if _, ok := secretValue["include_value"]; ok {
		t.Fatal("secret_value data source should always perform the explicitly requested value lookup")
	}
	kms := dataSourceAttributes("kms_key")
	if _, ok := kms["active_version"]; !ok {
		t.Fatal("KMS key data source is missing active_version")
	}
	if _, ok := kms["csr_pem"]; ok {
		t.Fatal("KMS key data source exposes certificate-only input")
	}
}

func TestResourceRefreshKeepsConfiguredParentIdentifiers(t *testing.T) {
	model := resourceModel{
		OrganizationID: types.StringValue("org-slug"),
		ProjectID:      types.StringValue("project-slug"),
		EnvironmentID:  types.StringValue("prod"),
		Name:           types.StringValue("configured-name"),
		CAID:           types.StringValue("ca-alias"),
		Purpose:        types.StringValue("server_auth"),
	}
	model.applyResponse(map[string]json.RawMessage{
		"id":              json.RawMessage(`"resource-id"`),
		"organization_id": json.RawMessage(`"org-uuid"`),
		"project_id":      json.RawMessage(`"project-uuid"`),
		"environment_id":  json.RawMessage(`"env-uuid"`),
		"name":            json.RawMessage(`"canonical-name"`),
		"ca_id":           json.RawMessage(`"ca-uuid"`),
		"purpose":         json.RawMessage(`"server_auth"`),
	}, false)
	if model.ID.ValueString() != "resource-id" || model.OrganizationID.ValueString() != "org-slug" || model.ProjectID.ValueString() != "project-slug" || model.EnvironmentID.ValueString() != "prod" {
		t.Fatalf("resource refresh changed configured identity fields: %#v", model)
	}
	if model.Name.ValueString() != "configured-name" || model.CAID.ValueString() != "ca-alias" {
		t.Fatalf("resource refresh changed configured names: %#v", model)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}
