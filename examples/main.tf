data "rivergate_organization" "selected" {
  resource_id = var.organization_id
}

resource "rivergate_project" "app" {
  organization_id = data.rivergate_organization.selected.id
  slug            = "example-app"
  display_name    = "Example application"
  description     = "Managed by Terraform"
}

resource "rivergate_environment" "production" {
  organization_id = data.rivergate_organization.selected.id
  project_id      = rivergate_project.app.id
  slug            = "production"
  display_name    = "Production"
}

resource "rivergate_secret" "database_password" {
  organization_id = data.rivergate_organization.selected.id
  project_id      = rivergate_project.app.id
  environment_id  = rivergate_environment.production.id
  name            = "database-password"
  type            = "opaque"
  value           = var.secret_value
  tags            = ["production", "database"]
}

resource "rivergate_kms_key" "app" {
  organization_id = data.rivergate_organization.selected.id
  project_id      = rivergate_project.app.id
  name            = "example-app-key"
  status          = "enabled"
}

resource "rivergate_certificate_authority" "root" {
  organization_id = data.rivergate_organization.selected.id
  project_id      = rivergate_project.app.id
  name            = "example-root-ca"
  common_name     = "Example Root CA"
  key_algorithm   = "ECDSA_P256"
  validity_days   = 3650
  policy_json = jsonencode({
    max_validity_days = 397
    allowed_dns       = ["example.internal"]
    allowed_eku       = ["server_auth", "client_auth"]
    required_eku      = []
    allow_ip          = false
    allow_email       = false
  })
}

resource "rivergate_certificate" "service" {
  organization_id = data.rivergate_organization.selected.id
  project_id      = rivergate_project.app.id
  ca_id           = rivergate_certificate_authority.root.id
  csr_pem         = var.certificate_csr_pem
  purpose         = "server_auth"
}

output "project_id" {
  value = rivergate_project.app.id
}

output "certificate_pem" {
  value = rivergate_certificate.service.certificate_pem
}
