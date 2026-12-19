package rivergate

import "github.com/hashicorp/terraform-plugin-framework/provider"

// New returns the RiverGate Terraform provider. The version is injected by the
// release build and is shared with the Pulumi bridge package.
func New(version string) provider.Provider {
	return &rivergateProvider{version: version}
}
