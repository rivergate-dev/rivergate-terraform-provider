package rivergate

import (
	"context"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	rivergateapi "github.com/rivergate-dev/rivergate-sdk-go"
)

type rivergateProvider struct{ version string }

type providerModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Token    types.String `tfsdk:"token"`
}

func (p *rivergateProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "rivergate"
	resp.Version = p.version
}

func (p *rivergateProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{Attributes: map[string]schema.Attribute{
		"endpoint": schema.StringAttribute{Optional: true, Description: "RiverGate API origin. May also be set with RIVERGATE_ENDPOINT."},
		"token":    schema.StringAttribute{Optional: true, Sensitive: true, Description: "RiverGate API bearer token. May also be set with RIVERGATE_TOKEN."},
	}}
}

func (p *rivergateProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint, token := strings.TrimSpace(os.Getenv("RIVERGATE_ENDPOINT")), os.Getenv("RIVERGATE_TOKEN")
	if !config.Endpoint.IsNull() && !config.Endpoint.IsUnknown() && config.Endpoint.ValueString() != "" {
		endpoint = strings.TrimSpace(config.Endpoint.ValueString())
	}
	if !config.Token.IsNull() && !config.Token.IsUnknown() && config.Token.ValueString() != "" {
		token = config.Token.ValueString()
	}
	client, err := rivergateapi.NewClient(endpoint, token)
	if err != nil {
		resp.Diagnostics.AddError("Invalid RiverGate provider configuration", err.Error())
		return
	}
	resp.ResourceData = client
	resp.DataSourceData = client
}

func (p *rivergateProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		func() resource.Resource { return &rivergateResource{kind: "project"} },
		func() resource.Resource { return &rivergateResource{kind: "environment"} },
		func() resource.Resource { return &rivergateResource{kind: "secret"} },
		func() resource.Resource { return &rivergateResource{kind: "kms_key"} },
		func() resource.Resource { return &rivergateResource{kind: "certificate_authority"} },
		func() resource.Resource { return &rivergateResource{kind: "certificate"} },
	}
}

func (p *rivergateProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		func() datasource.DataSource { return &rivergateDataSource{kind: "organization"} },
		func() datasource.DataSource { return &rivergateDataSource{kind: "project"} },
		func() datasource.DataSource { return &rivergateDataSource{kind: "environment"} },
		func() datasource.DataSource { return &rivergateDataSource{kind: "secret"} },
		func() datasource.DataSource { return &rivergateDataSource{kind: "secret_value"} },
		func() datasource.DataSource { return &rivergateDataSource{kind: "kms_key"} },
		func() datasource.DataSource { return &rivergateDataSource{kind: "certificate_authority"} },
		func() datasource.DataSource { return &rivergateDataSource{kind: "certificate"} },
	}
}
