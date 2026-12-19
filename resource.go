package rivergate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rs "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	api "github.com/rivergate-dev/rivergate-sdk-go"
)

type rivergateResource struct {
	kind   string
	client *api.Client
}

type resourceModel struct {
	OrganizationID       types.String `tfsdk:"organization_id"`
	ProjectID            types.String `tfsdk:"project_id"`
	EnvironmentID        types.String `tfsdk:"environment_id"`
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	Slug                 types.String `tfsdk:"slug"`
	DisplayName          types.String `tfsdk:"display_name"`
	Description          types.String `tfsdk:"description"`
	Type                 types.String `tfsdk:"type"`
	Value                types.String `tfsdk:"value"`
	Tags                 types.List   `tfsdk:"tags"`
	ExpiresAt            types.String `tfsdk:"expires_at"`
	Status               types.String `tfsdk:"status"`
	CommonName           types.String `tfsdk:"common_name"`
	KeyAlgorithm         types.String `tfsdk:"key_algorithm"`
	ValidityDays         types.Int64  `tfsdk:"validity_days"`
	PathLength           types.Int64  `tfsdk:"path_length"`
	ParentCAID           types.String `tfsdk:"parent_ca_id"`
	PolicyJSON           types.String `tfsdk:"policy_json"`
	CSRPEM               types.String `tfsdk:"csr_pem"`
	Purpose              types.String `tfsdk:"purpose"`
	CertificatePEM       types.String `tfsdk:"certificate_pem"`
	CertificateChainPEM  types.String `tfsdk:"certificate_chain_pem"`
	SerialNumber         types.String `tfsdk:"serial_number"`
	NotAfter             types.String `tfsdk:"not_after"`
	CAID                 types.String `tfsdk:"ca_id"`
	RevocationReasonCode types.Int64  `tfsdk:"revocation_reason_code"`
	ResourceID           types.String `tfsdk:"resource_id"`
	IncludeValue         types.Bool   `tfsdk:"include_value"`
	Version              types.Int64  `tfsdk:"version"`
	SecretVersion        types.Int64  `tfsdk:"secret_version"`
	ActiveVersion        types.Int64  `tfsdk:"active_version"`
}

func (r *rivergateResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "rivergate_" + r.kind
}

func (r *rivergateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := resourceAttributes(r.kind)
	replace := map[string][]string{
		"project":               {"organization_id", "slug"},
		"environment":           {"organization_id", "project_id", "slug"},
		"secret":                {"organization_id", "project_id", "environment_id", "name"},
		"kms_key":               {"organization_id", "project_id", "name"},
		"certificate_authority": {"organization_id", "project_id", "name", "common_name", "key_algorithm", "validity_days", "path_length", "parent_ca_id", "policy_json"},
		"certificate":           {"organization_id", "project_id", "ca_id"},
	}
	for _, name := range replace[r.kind] {
		switch attribute := attributes[name].(type) {
		case rs.StringAttribute:
			attribute.PlanModifiers = append(attribute.PlanModifiers, stringplanmodifier.RequiresReplace())
			attributes[name] = attribute
		case rs.Int64Attribute:
			attribute.PlanModifiers = append(attribute.PlanModifiers, int64planmodifier.RequiresReplace())
			attributes[name] = attribute
		}
	}
	resp.Schema = rs.Schema{
		Description: resourceDescription(r.kind),
		Attributes:  attributes,
	}
}

func resourceDescription(kind string) string {
	descriptions := map[string]string{
		"project":               "Creates, updates, imports, and deletes an organization project. Organization and slug are immutable; display name and description can be updated.",
		"environment":           "Creates, updates, imports, and deletes a project environment. Organization, project, and slug are immutable; display name can be updated.",
		"secret":                "Stores a versioned ANUBIS secret. Updates append a version. Plaintext is sensitive and stored in state; refresh reads metadata only.",
		"kms_key":               "Manages a project KMS key and its enabled state. Deletion disables the key if needed and requests delayed destruction; second-person confirmation is separate.",
		"certificate_authority": "Manages a HORUS root or intermediate certificate authority. Identity and policy are immutable after creation. Destruction is irreversible.",
		"certificate":           "Issues a HORUS certificate from a caller-generated CSR. Updating the CSR or purpose renews it; deletion revokes it. The private key stays outside RiverGate.",
	}
	if description, ok := descriptions[kind]; ok {
		return description
	}
	return "Manages a RiverGate " + strings.ReplaceAll(kind, "_", " ") + " resource."
}

func resourceAttributes(kind string) map[string]rs.Attribute {
	optionalString := func(description string) rs.Attribute {
		return rs.StringAttribute{Optional: true, Computed: true, Description: description, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	}
	requiredString := func(description string) rs.Attribute {
		return rs.StringAttribute{Required: true, Description: description}
	}
	computedString := func(description string) rs.Attribute {
		return rs.StringAttribute{Computed: true, Description: description}
	}
	computedInt := func(description string) rs.Attribute {
		return rs.Int64Attribute{Computed: true, Description: description}
	}
	common := map[string]rs.Attribute{
		"organization_id": requiredString("Organization slug or ID."),
		"id":              computedString("RiverGate resource ID."),
	}
	parentProject := func() map[string]rs.Attribute {
		return map[string]rs.Attribute{
			"organization_id": requiredString("Organization slug or ID."),
			"project_id":      requiredString("Parent project ID or slug."),
			"id":              computedString("RiverGate resource ID."),
		}
	}
	switch kind {
	case "project":
		return mergeResourceAttributes(common, map[string]rs.Attribute{
			"slug":         requiredString("Project slug."),
			"display_name": requiredString("Project display name."),
			"description":  optionalString("Optional project description."),
		})
	case "environment":
		return mergeResourceAttributes(parentProject(), map[string]rs.Attribute{
			"slug":         requiredString("Environment slug."),
			"display_name": requiredString("Environment display name."),
		})
	case "secret":
		return mergeResourceAttributes(parentProject(), map[string]rs.Attribute{
			"environment_id": requiredString("Parent environment ID or slug."),
			"name":           requiredString("Secret name."),
			"value":          rs.StringAttribute{Required: true, Sensitive: true, Description: "Secret plaintext input. Terraform state contains this value and must be encrypted and access-controlled."},
			"type":           optionalString("Secret type, such as opaque or JSON."),
			"tags":           rs.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, Description: "Secret tags."},
			"description":    optionalString("Optional secret description."),
			"expires_at":     optionalString("Optional secret expiry timestamp in RFC3339 format."),
			"secret_version": computedInt("Current secret version number."),
		})
	case "kms_key":
		return mergeResourceAttributes(parentProject(), map[string]rs.Attribute{
			"name":           requiredString("KMS key name."),
			"status":         optionalString("KMS key lifecycle status; new keys are created enabled."),
			"active_version": computedInt("Active KMS key version number."),
		})
	case "certificate_authority":
		return mergeResourceAttributes(parentProject(), map[string]rs.Attribute{
			"name":          requiredString("Certificate authority name."),
			"common_name":   requiredString("Certificate authority common name."),
			"key_algorithm": optionalString("Certificate authority key algorithm; immutable after creation."),
			"validity_days": rs.Int64Attribute{Required: true, Description: "Certificate authority validity in days."},
			"path_length":   rs.Int64Attribute{Optional: true, Computed: true, Description: "Maximum subordinate CA path length.", PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}},
			"parent_ca_id":  rs.StringAttribute{Optional: true, Description: "Parent authority ID for an intermediate CA."},
			"policy_json":   requiredString("HORUS certificate policy encoded as a JSON object."),
			"status":        optionalString("Certificate authority lifecycle status."),
			"not_after":     computedString("Certificate authority expiration time."),
		})
	case "certificate":
		return mergeResourceAttributes(parentProject(), map[string]rs.Attribute{
			"ca_id":                  requiredString("Issuing HORUS authority ID."),
			"csr_pem":                requiredString("Certificate signing request in PEM format. The corresponding private key remains client-side."),
			"purpose":                requiredString("HORUS certificate purpose."),
			"revocation_reason_code": rs.Int64Attribute{Optional: true, Description: "RFC 5280 revocation reason code. Defaults to 5 when deleting a certificate resource."},
			"status":                 computedString("Issued certificate lifecycle status."),
			"certificate_pem":        computedString("Issued public certificate PEM."),
			"certificate_chain_pem":  computedString("Issued public certificate chain PEM."),
			"serial_number":          computedString("Issued certificate serial number."),
			"not_after":              computedString("Certificate expiration time."),
		})
	default:
		return map[string]rs.Attribute{}
	}
}

func mergeResourceAttributes(groups ...map[string]rs.Attribute) map[string]rs.Attribute {
	merged := make(map[string]rs.Attribute)
	for _, group := range groups {
		for name, attribute := range group {
			merged[name] = attribute
		}
	}
	return merged
}

func (r *rivergateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*api.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *rivergate.Client, got %T", req.ProviderData))
		return
	}
	r.client = client
}

func (r *rivergateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "Configure the RiverGate provider before creating resources.")
		return
	}
	method, endpoint, body, err := data.createRequest(r.kind)
	if err != nil {
		resp.Diagnostics.AddError("Invalid resource configuration", err.Error())
		return
	}
	var result map[string]json.RawMessage
	if err := r.client.Do(ctx, method, endpoint, body, &result); err != nil {
		resp.Diagnostics.AddError("RiverGate API request failed", err.Error())
		return
	}
	data.applyResponse(result, false)
	if data.ID.IsNull() || data.ID.ValueString() == "" {
		resp.Diagnostics.AddError("RiverGate returned no resource ID", "The create response did not contain an id. The resource cannot be tracked safely.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *rivergateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := r.readRemote(ctx, data)
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("RiverGate API read failed", err.Error())
		return
	}
	data.applyResponse(result, false)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *rivergateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state resourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	method, endpoint, body, err := plan.updateRequest(r.kind)
	if err != nil {
		resp.Diagnostics.AddError("Invalid resource update", err.Error())
		return
	}
	var result map[string]json.RawMessage
	if err := r.client.Do(ctx, method, endpoint, body, &result); err != nil {
		resp.Diagnostics.AddError("RiverGate API update failed", err.Error())
		return
	}
	if len(result) == 0 {
		result = map[string]json.RawMessage{}
	}
	plan.applyResponse(result, false)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *rivergateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data resourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.deleteRemote(ctx, data); err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("RiverGate API delete failed", err.Error())
	}
}

func (r *rivergateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	want := map[string]int{"project": 2, "environment": 3, "secret": 4, "kms_key": 3, "certificate_authority": 3, "certificate": 3}[r.kind]
	if len(parts) != want {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Use %d slash-separated fields for rivergate_%s: %s", want, r.kind, importFormat(r.kind)))
		return
	}
	set := func(name, value string) {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
	}
	switch r.kind {
	case "project":
		set("organization_id", parts[0])
		set("id", parts[1])
	case "environment":
		set("organization_id", parts[0])
		set("project_id", parts[1])
		set("id", parts[2])
	case "secret":
		set("organization_id", parts[0])
		set("project_id", parts[1])
		set("environment_id", parts[2])
		set("id", parts[3])
	default:
		set("organization_id", parts[0])
		set("project_id", parts[1])
		set("id", parts[2])
	}
}

func importFormat(kind string) string {
	switch kind {
	case "project":
		return "ORG_ID/PROJECT_ID"
	case "environment":
		return "ORG_ID/PROJECT_ID/ENVIRONMENT_ID"
	case "secret":
		return "ORG_ID/PROJECT_ID/ENVIRONMENT_ID/SECRET_ID"
	default:
		return "ORG_ID/PROJECT_ID/RESOURCE_ID"
	}
}

func (d resourceModel) createRequest(kind string) (string, string, any, error) {
	base := orgPath(d.OrganizationID.ValueString())
	switch kind {
	case "project":
		if empty(d.Slug) || empty(d.DisplayName) {
			return "", "", nil, errors.New("slug and display_name are required for a project")
		}
		return http.MethodPost, base + "/projects", map[string]any{"slug": d.Slug.ValueString(), "display_name": d.DisplayName.ValueString(), "description": value(d.Description)}, nil
	case "environment":
		if empty(d.ProjectID) || empty(d.Slug) || empty(d.DisplayName) {
			return "", "", nil, errors.New("project_id, slug, and display_name are required for an environment")
		}
		return http.MethodPost, projectPath(d) + "/environments", map[string]any{"slug": d.Slug.ValueString(), "display_name": d.DisplayName.ValueString()}, nil
	case "secret":
		if empty(d.ProjectID) || empty(d.EnvironmentID) || empty(d.Name) || empty(d.Value) {
			return "", "", nil, errors.New("project_id, environment_id, name, and value are required for a secret")
		}
		body := map[string]any{"name": d.Name.ValueString(), "value": d.Value.ValueString(), "type": defaultValue(d.Type, "opaque"), "description": value(d.Description), "tags": stringList(d.Tags)}
		if !empty(d.ExpiresAt) {
			body["expires_at"] = d.ExpiresAt.ValueString()
		}
		return http.MethodPost, environmentPath(d) + "/secrets", body, nil
	case "kms_key":
		if empty(d.ProjectID) || empty(d.Name) {
			return "", "", nil, errors.New("project_id and name are required for a KMS key")
		}
		if !empty(d.Status) && d.Status.ValueString() != "enabled" {
			return "", "", nil, errors.New("new KMS keys are created enabled; use a later plan to disable the key")
		}
		return http.MethodPost, kmsPath(d) + "/keys", map[string]any{"name": d.Name.ValueString()}, nil
	case "certificate_authority":
		if empty(d.ProjectID) || empty(d.Name) || empty(d.CommonName) || d.ValidityDays.IsNull() || empty(d.PolicyJSON) {
			return "", "", nil, errors.New("project_id, name, common_name, validity_days, and policy_json are required for a certificate authority")
		}
		if !empty(d.Status) && d.Status.ValueString() != "active" {
			return "", "", nil, errors.New("new certificate authorities are created active; change status in a later plan")
		}
		policy, err := decodeJSONField(d.PolicyJSON.ValueString())
		if err != nil {
			return "", "", nil, fmt.Errorf("policy_json: %w", err)
		}
		body := map[string]any{"name": d.Name.ValueString(), "common_name": d.CommonName.ValueString(), "validity_days": d.ValidityDays.ValueInt64(), "policy": policy}
		if !empty(d.KeyAlgorithm) {
			body["key_algorithm"] = d.KeyAlgorithm.ValueString()
		}
		if !d.PathLength.IsNull() {
			body["path_length"] = d.PathLength.ValueInt64()
		}
		if !empty(d.ParentCAID) {
			return http.MethodPost, projectPath(d) + "/certificate-authorities/" + esc(d.ParentCAID.ValueString()) + "/intermediates", body, nil
		}
		return http.MethodPost, projectPath(d) + "/certificate-authorities", body, nil
	case "certificate":
		if empty(d.ProjectID) || empty(d.CAID) || empty(d.CSRPEM) || empty(d.Purpose) {
			return "", "", nil, errors.New("project_id, ca_id, csr_pem, and purpose are required for a certificate")
		}
		return http.MethodPost, projectPath(d) + "/certificate-authorities/" + esc(d.CAID.ValueString()) + "/certificates", map[string]any{"csr_pem": d.CSRPEM.ValueString(), "purpose": d.Purpose.ValueString()}, nil
	default:
		return "", "", nil, fmt.Errorf("unsupported resource kind %q", kind)
	}
}

func (d resourceModel) updateRequest(kind string) (string, string, any, error) {
	base := projectPath(d)
	switch kind {
	case "project":
		return http.MethodPut, base, map[string]any{"display_name": value(d.DisplayName), "description": value(d.Description)}, nil
	case "environment":
		return http.MethodPut, base + "/environments/" + esc(d.ID.ValueString()), map[string]any{"display_name": value(d.DisplayName)}, nil
	case "secret":
		body := map[string]any{"name": value(d.Name), "value": value(d.Value), "type": defaultValue(d.Type, "opaque"), "description": value(d.Description), "tags": stringList(d.Tags)}
		if !empty(d.ExpiresAt) {
			body["expires_at"] = d.ExpiresAt.ValueString()
		}
		return http.MethodPut, environmentPath(d) + "/secrets/" + esc(d.ID.ValueString()), body, nil
	case "kms_key":
		if d.Status.ValueString() != "enabled" && d.Status.ValueString() != "disabled" {
			return "", "", nil, errors.New("KMS key status must be enabled or disabled")
		}
		return http.MethodPut, kmsPath(d) + "/keys/" + esc(d.ID.ValueString()), map[string]any{"status": d.Status.ValueString()}, nil
	case "certificate_authority":
		if empty(d.Status) {
			return "", "", nil, errors.New("status is required when changing a certificate authority")
		}
		return http.MethodPut, base + "/certificate-authorities/" + esc(d.ID.ValueString()) + "/status", map[string]any{"status": d.Status.ValueString()}, nil
	case "certificate":
		return http.MethodPost, base + "/certificates/" + esc(d.ID.ValueString()) + "/renew", map[string]any{"csr_pem": value(d.CSRPEM), "purpose": defaultValue(d.Purpose, "server_auth")}, nil
	default:
		return "", "", nil, fmt.Errorf("updates are not supported for resource kind %q", kind)
	}
}

func (r *rivergateResource) readRemote(ctx context.Context, d resourceModel) (map[string]json.RawMessage, error) {
	var result map[string]json.RawMessage
	id := esc(d.ID.ValueString())
	var err error
	switch r.kind {
	case "project":
		err = r.client.Do(ctx, http.MethodGet, orgPath(d.OrganizationID.ValueString())+"/projects/"+id, nil, &result)
	case "environment":
		err = r.client.Do(ctx, http.MethodGet, projectPath(d)+"/environments/"+id, nil, &result)
	case "secret":
		err = r.client.Do(ctx, http.MethodGet, environmentPath(d)+"/secrets/"+id, nil, &result)
	case "kms_key":
		keys, e := r.client.ListKMSKeys(ctx, d.OrganizationID.ValueString(), d.ProjectID.ValueString())
		err = e
		for _, item := range keys {
			if item.ID == d.ID.ValueString() {
				result = marshalMap(item)
				break
			}
		}
		if err == nil && result == nil {
			err = &api.APIError{StatusCode: http.StatusNotFound, Code: "not_found"}
		}
	case "certificate_authority":
		items, e := r.client.ListCertificateAuthorities(ctx, d.OrganizationID.ValueString(), d.ProjectID.ValueString())
		err = e
		for _, item := range items {
			if item.ID == d.ID.ValueString() {
				result = marshalMap(item)
				break
			}
		}
		if err == nil && result == nil {
			err = &api.APIError{StatusCode: http.StatusNotFound, Code: "not_found"}
		}
	case "certificate":
		var item api.Certificate
		item, err = r.client.GetCertificate(ctx, d.OrganizationID.ValueString(), d.ProjectID.ValueString(), d.ID.ValueString())
		if err == nil {
			result = marshalMap(item)
		}
	default:
		err = fmt.Errorf("unsupported resource kind %q", r.kind)
	}
	return result, err
}

func (r *rivergateResource) deleteRemote(ctx context.Context, d resourceModel) error {
	id := esc(d.ID.ValueString())
	switch r.kind {
	case "project":
		return r.client.Do(ctx, http.MethodDelete, orgPath(d.OrganizationID.ValueString())+"/projects/"+id, nil, nil)
	case "environment":
		return r.client.Do(ctx, http.MethodDelete, projectPath(d)+"/environments/"+id, nil, nil)
	case "secret":
		return r.client.Do(ctx, http.MethodDelete, environmentPath(d)+"/secrets/"+id, nil, nil)
	case "kms_key":
		if value(d.Status) != "disabled" {
			if _, err := r.client.SetKMSKeyStatus(ctx, d.OrganizationID.ValueString(), d.ProjectID.ValueString(), d.ID.ValueString(), "disabled"); err != nil {
				return err
			}
		}
		_, err := r.client.RequestKMSKeyDestruction(ctx, d.OrganizationID.ValueString(), d.ProjectID.ValueString(), d.ID.ValueString())
		return err
	case "certificate_authority":
		return r.client.DestroyCertificateAuthority(ctx, d.OrganizationID.ValueString(), d.ProjectID.ValueString(), d.ID.ValueString())
	case "certificate":
		reason := 5
		if !d.RevocationReasonCode.IsNull() {
			reason = int(d.RevocationReasonCode.ValueInt64())
		}
		return r.client.RevokeCertificate(ctx, d.OrganizationID.ValueString(), d.ProjectID.ValueString(), d.ID.ValueString(), reason)
	default:
		return fmt.Errorf("unsupported resource kind %q", r.kind)
	}
}

func (d *resourceModel) applyResponse(response map[string]json.RawMessage, includeConfiguredFields bool) {
	decodeString := func(key string, target *types.String) {
		if raw, ok := response[key]; ok {
			var v string
			if json.Unmarshal(raw, &v) == nil {
				*target = types.StringValue(v)
			}
		}
	}
	decodeInt := func(key string, target *types.Int64) {
		if raw, ok := response[key]; ok {
			var v int64
			if json.Unmarshal(raw, &v) == nil {
				*target = types.Int64Value(v)
			}
		}
	}
	decodeString("id", &d.ID)
	decodeString("description", &d.Description)
	decodeString("type", &d.Type)
	decodeString("status", &d.Status)
	if includeConfiguredFields || empty(d.KeyAlgorithm) {
		decodeString("key_algorithm", &d.KeyAlgorithm)
	}
	decodeString("certificate_pem", &d.CertificatePEM)
	decodeString("certificate_chain_pem", &d.CertificateChainPEM)
	decodeString("serial_number", &d.SerialNumber)
	decodeString("not_after", &d.NotAfter)
	decodeInt("version", &d.SecretVersion)
	decodeInt("active_version", &d.ActiveVersion)
	if raw, ok := response["expires_at"]; ok && string(raw) != "null" {
		var v string
		if json.Unmarshal(raw, &v) == nil {
			d.ExpiresAt = types.StringValue(v)
		}
	}
	if includeConfiguredFields {
		decodeInt("validity_days", &d.ValidityDays)
		decodeString("organization_id", &d.OrganizationID)
		decodeString("project_id", &d.ProjectID)
		decodeString("environment_id", &d.EnvironmentID)
		decodeString("name", &d.Name)
		decodeString("slug", &d.Slug)
		decodeString("display_name", &d.DisplayName)
		decodeString("common_name", &d.CommonName)
		decodeString("parent_ca_id", &d.ParentCAID)
		decodeString("ca_id", &d.CAID)
		decodeString("purpose", &d.Purpose)
	}
	if includeConfiguredFields || d.PathLength.IsNull() || d.PathLength.IsUnknown() {
		decodeInt("path_length", &d.PathLength)
	}
	if includeConfiguredFields {
		if raw, ok := response["policy"]; ok && string(raw) != "null" {
			d.PolicyJSON = types.StringValue(string(raw))
		}
	}
	if raw, ok := response["tags"]; ok {
		var values []string
		if json.Unmarshal(raw, &values) == nil {
			list, diags := types.ListValueFrom(context.Background(), types.StringType, values)
			if !diags.HasError() {
				d.Tags = list
			}
		}
	}
}

func orgPath(org string) string { return "/api/v1/organizations/" + esc(org) }
func projectPath(d resourceModel) string {
	return orgPath(d.OrganizationID.ValueString()) + "/projects/" + esc(d.ProjectID.ValueString())
}
func environmentPath(d resourceModel) string {
	return projectPath(d) + "/environments/" + esc(d.EnvironmentID.ValueString())
}
func kmsPath(d resourceModel) string { return projectPath(d) + "/kms" }
func esc(value string) string        { return url.PathEscape(value) }
func value(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	return v.ValueString()
}
func empty(v types.String) bool { return strings.TrimSpace(value(v)) == "" }
func defaultValue(v types.String, fallback string) string {
	if empty(v) {
		return fallback
	}
	return value(v)
}
func stringList(v types.List) []string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	var out []string
	_ = v.ElementsAs(context.Background(), &out, false)
	return out
}
func decodeJSONField(raw string) (any, error) {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil, err
	}
	return value, nil
}
func marshalMap(value any) map[string]json.RawMessage {
	encoded, _ := json.Marshal(value)
	var result map[string]json.RawMessage
	_ = json.Unmarshal(encoded, &result)
	return result
}
func isNotFound(err error) bool {
	var apiErr *api.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

var _ resource.Resource = (*rivergateResource)(nil)
var _ resource.ResourceWithConfigure = (*rivergateResource)(nil)
var _ resource.ResourceWithImportState = (*rivergateResource)(nil)
