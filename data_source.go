package rivergate

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	ds "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	api "github.com/rivergate-dev/rivergate-sdk-go"
)

type rivergateDataSource struct {
	kind   string
	client *api.Client
}

func (d *rivergateDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "rivergate_" + d.kind
}

func (d *rivergateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = ds.Schema{
		Description: dataSourceDescription(d.kind),
		Attributes:  dataSourceAttributes(d.kind),
	}
}

func dataSourceDescription(kind string) string {
	descriptions := map[string]string{
		"organization":          "Reads organization metadata by resource ID or slug.",
		"project":               "Reads project metadata within an organization by project ID or slug.",
		"environment":           "Reads environment metadata within a project by environment ID or slug.",
		"secret":                "Reads ANUBIS secret metadata by ID or name. Plaintext is fetched only when include_value is enabled; that read is audited.",
		"secret_value":          "Fetches one secret version using the audited ANUBIS value endpoint. The plaintext result is sensitive.",
		"kms_key":               "Reads project KMS key metadata by key ID or name.",
		"certificate_authority": "Reads HORUS certificate authority metadata by authority ID or name.",
		"certificate":           "Reads public HORUS certificate metadata by certificate ID. Private keys are never returned.",
	}
	if description, ok := descriptions[kind]; ok {
		return description
	}
	return "Reads RiverGate " + strings.ReplaceAll(kind, "_", " ") + " metadata."
}

func dataSourceAttributes(kind string) map[string]ds.Attribute {
	selectorString := func(description string) ds.Attribute {
		return ds.StringAttribute{Optional: true, Computed: true, Description: description}
	}
	computedString := func(description string) ds.Attribute {
		return ds.StringAttribute{Computed: true, Description: description}
	}
	computedInt := func(description string) ds.Attribute {
		return ds.Int64Attribute{Computed: true, Description: description}
	}
	projectScope := func() map[string]ds.Attribute {
		return map[string]ds.Attribute{
			"organization_id": selectorString("Organization ID or slug."),
			"project_id":      selectorString("Project ID or slug."),
			"id":              computedString("RiverGate resource ID."),
		}
	}
	secretScope := func() map[string]ds.Attribute {
		return mergeDataSourceAttributes(projectScope(), map[string]ds.Attribute{
			"environment_id": selectorString("Environment ID or slug."),
		})
	}
	lookupID := func() map[string]ds.Attribute {
		return map[string]ds.Attribute{
			"resource_id": ds.StringAttribute{Optional: true, Description: "Resource ID; may be omitted when a supported name or slug selector is supplied."},
		}
	}
	switch kind {
	case "organization":
		return mergeDataSourceAttributes(map[string]ds.Attribute{
			"id": computedString("RiverGate organization ID."),
		}, lookupID(), map[string]ds.Attribute{
			"slug":        selectorString("Organization slug selector."),
			"name":        computedString("Organization name."),
			"description": computedString("Organization description."),
			"status":      computedString("Organization lifecycle status."),
		})
	case "project":
		return mergeDataSourceAttributes(map[string]ds.Attribute{
			"organization_id": selectorString("Organization ID or slug."),
			"id":              computedString("RiverGate project ID."),
		}, lookupID(), map[string]ds.Attribute{
			"slug":         selectorString("Project slug selector."),
			"display_name": computedString("Project display name."),
			"description":  computedString("Project description."),
		})
	case "environment":
		return mergeDataSourceAttributes(projectScope(), lookupID(), map[string]ds.Attribute{
			"slug":         selectorString("Environment slug selector."),
			"display_name": computedString("Environment display name."),
		})
	case "secret", "secret_value":
		attributes := mergeDataSourceAttributes(secretScope(), lookupID(), map[string]ds.Attribute{
			"name":           selectorString("Secret name selector."),
			"type":           computedString("Secret value type."),
			"value":          ds.StringAttribute{Computed: true, Sensitive: true, Description: "Plaintext secret value returned only by an explicit audited value lookup."},
			"tags":           ds.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Secret tags."},
			"description":    computedString("Secret description."),
			"expires_at":     computedString("Secret expiration time."),
			"secret_version": computedInt("Current secret version number."),
			"version":        ds.Int64Attribute{Optional: true, Description: "Secret version number; zero selects the current version."},
		})
		if kind == "secret" {
			attributes["include_value"] = ds.BoolAttribute{Optional: true, Description: "Explicitly fetch and audit the secret value."}
		}
		return attributes
	case "kms_key":
		return mergeDataSourceAttributes(projectScope(), lookupID(), map[string]ds.Attribute{
			"name":           selectorString("KMS key name selector."),
			"status":         computedString("KMS key lifecycle status."),
			"active_version": computedInt("Active KMS key version number."),
		})
	case "certificate_authority":
		return mergeDataSourceAttributes(projectScope(), lookupID(), map[string]ds.Attribute{
			"name":          selectorString("Certificate authority name selector."),
			"common_name":   computedString("Certificate authority common name."),
			"key_algorithm": computedString("Certificate authority key algorithm."),
			"validity_days": computedInt("Certificate authority validity in days."),
			"path_length":   computedInt("Maximum subordinate CA path length."),
			"parent_ca_id":  computedString("Parent authority ID for an intermediate CA."),
			"policy_json":   computedString("HORUS certificate policy encoded as JSON."),
			"status":        computedString("Certificate authority lifecycle status."),
			"not_after":     computedString("Certificate authority expiration time."),
		})
	case "certificate":
		return mergeDataSourceAttributes(projectScope(), lookupID(), map[string]ds.Attribute{
			"ca_id":                 computedString("Issuing HORUS authority ID."),
			"csr_pem":               computedString("Certificate signing request in PEM format."),
			"purpose":               computedString("HORUS certificate purpose."),
			"status":                computedString("Issued certificate lifecycle status."),
			"certificate_pem":       computedString("Issued public certificate PEM."),
			"certificate_chain_pem": computedString("Issued public certificate chain PEM."),
			"serial_number":         computedString("Issued certificate serial number."),
			"not_after":             computedString("Certificate expiration time."),
		})
	default:
		return map[string]ds.Attribute{}
	}
}

func mergeDataSourceAttributes(groups ...map[string]ds.Attribute) map[string]ds.Attribute {
	merged := make(map[string]ds.Attribute)
	for _, group := range groups {
		for name, attribute := range group {
			merged[name] = attribute
		}
	}
	return merged
}

func (d *rivergateDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*api.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *rivergate.Client, got %T", req.ProviderData))
		return
	}
	d.client = client
}

func (d *rivergateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model resourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "Configure the RiverGate provider before reading data sources.")
		return
	}
	result, err := d.lookup(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("RiverGate data source lookup failed", err.Error())
		return
	}
	model.applyResponse(result, true)
	if d.kind == "secret_value" || (d.kind == "secret" && !model.IncludeValue.IsNull() && model.IncludeValue.ValueBool()) {
		if empty(model.OrganizationID) || empty(model.ProjectID) || empty(model.EnvironmentID) || empty(model.ID) {
			resp.Diagnostics.AddError("Secret value lookup needs a complete secret identity", "Set organization_id, project_id, environment_id, and resource_id (or select a secret by name).")
			return
		}
		version := int(model.Version.ValueInt64())
		value, valueErr := d.client.GetSecretValue(ctx, model.OrganizationID.ValueString(), model.ProjectID.ValueString(), model.EnvironmentID.ValueString(), model.ID.ValueString(), version)
		if valueErr != nil {
			resp.Diagnostics.AddError("RiverGate audited secret value read failed", valueErr.Error())
			return
		}
		model.Value = types.StringValue(value)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (d *rivergateDataSource) lookup(ctx context.Context, m resourceModel) (map[string]json.RawMessage, error) {
	byID := value(m.ResourceID)
	var err error
	switch d.kind {
	case "organization":
		items, e := d.client.ListOrganizations(ctx)
		err = e
		for _, item := range items {
			if item.ID == byID || item.Slug == value(m.Slug) {
				return marshalMap(item), nil
			}
		}
	case "project":
		if empty(m.OrganizationID) {
			return nil, fmt.Errorf("organization_id is required")
		}
		items, e := d.client.ListProjects(ctx, m.OrganizationID.ValueString())
		err = e
		for _, item := range items {
			if item.ID == byID || item.Slug == value(m.Slug) {
				return marshalMap(item), nil
			}
		}
	case "environment":
		if empty(m.OrganizationID) || empty(m.ProjectID) {
			return nil, fmt.Errorf("organization_id and project_id are required")
		}
		items, e := d.client.ListEnvironments(ctx, m.OrganizationID.ValueString(), m.ProjectID.ValueString())
		err = e
		for _, item := range items {
			if item.ID == byID || item.Slug == value(m.Slug) {
				return marshalMap(item), nil
			}
		}
	case "secret", "secret_value":
		if empty(m.OrganizationID) || empty(m.ProjectID) || empty(m.EnvironmentID) {
			return nil, fmt.Errorf("organization_id, project_id, and environment_id are required")
		}
		if byID != "" {
			var item api.Secret
			item, err = d.client.GetSecret(ctx, m.OrganizationID.ValueString(), m.ProjectID.ValueString(), m.EnvironmentID.ValueString(), byID)
			if err == nil {
				return marshalMap(item), nil
			}
		} else {
			name := value(m.Name)
			if name == "" {
				return nil, fmt.Errorf("set resource_id or name")
			}
			cursor := ""
			for {
				page, e := d.client.ListSecrets(ctx, m.OrganizationID.ValueString(), m.ProjectID.ValueString(), m.EnvironmentID.ValueString(), cursor, 100)
				if e != nil {
					return nil, e
				}
				for _, item := range page.Items {
					if item.Name == name {
						return marshalMap(item), nil
					}
				}
				if page.NextCursor == "" {
					break
				}
				cursor = page.NextCursor
			}
		}
	case "kms_key":
		if empty(m.OrganizationID) || empty(m.ProjectID) {
			return nil, fmt.Errorf("organization_id and project_id are required")
		}
		items, e := d.client.ListKMSKeys(ctx, m.OrganizationID.ValueString(), m.ProjectID.ValueString())
		err = e
		for _, item := range items {
			if item.ID == byID || item.Name == value(m.Name) {
				return marshalMap(item), nil
			}
		}
	case "certificate_authority":
		if empty(m.OrganizationID) || empty(m.ProjectID) {
			return nil, fmt.Errorf("organization_id and project_id are required")
		}
		items, e := d.client.ListCertificateAuthorities(ctx, m.OrganizationID.ValueString(), m.ProjectID.ValueString())
		err = e
		for _, item := range items {
			if item.ID == byID || item.Name == value(m.Name) {
				return marshalMap(item), nil
			}
		}
	case "certificate":
		if empty(m.OrganizationID) || empty(m.ProjectID) || byID == "" {
			return nil, fmt.Errorf("organization_id, project_id, and resource_id are required")
		}
		var item api.Certificate
		item, err = d.client.GetCertificate(ctx, m.OrganizationID.ValueString(), m.ProjectID.ValueString(), byID)
		if err == nil {
			return marshalMap(item), nil
		}
	default:
		return nil, fmt.Errorf("unsupported data source kind %q", d.kind)
	}
	if err != nil {
		return nil, err
	}
	return nil, &api.APIError{StatusCode: http.StatusNotFound, Code: "not_found", Message: "No matching RiverGate resource was found"}
}

var _ datasource.DataSource = (*rivergateDataSource)(nil)
var _ datasource.DataSourceWithConfigure = (*rivergateDataSource)(nil)
