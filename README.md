# RiverGate Terraform Provider

Terraform provider for the RiverGate control plane. It manages projects, environments, ANUBIS secrets and project KMS keys, plus HORUS certificate authorities and certificates. It can also read organization metadata.

## Requirements

- Terraform 1.8 or newer.
- RiverGate API token with least-privilege policies for the managed resources.
- HTTPS to a deployed RiverGate API. Plain HTTP is accepted only for loopback development endpoints.

## Configure

```hcl
terraform {
  required_providers {
    rivergate = {
      source  = "rivergate-dev/rivergate"
      version = "~> 0.1"
    }
  }
}

provider "rivergate" {
  endpoint = "https://rivergate.example.com"
  # Prefer RIVERGATE_TOKEN from the environment or a Terraform-managed secret store.
}
```

`endpoint` and `token` can be supplied as `RIVERGATE_ENDPOINT` and `RIVERGATE_TOKEN`. Do not commit tokens or plaintext secret inputs to HCL or variable files.

## Managed resource coverage

| Terraform type | RiverGate API lifecycle |
| --- | --- |
| `rivergate_project` | Create, read, update, delete and import projects. |
| `rivergate_environment` | Create, read, update, delete and import environments. |
| `rivergate_secret` | Create, read metadata, append versions by update, delete and import. Secret plaintext is marked sensitive in plans and state. |
| `rivergate_kms_key` | Create, read, enable/disable and request delayed destruction. |
| `rivergate_certificate_authority` | Create root or intermediate authority, read, suspend/activate and destroy. |
| `rivergate_certificate` | Issue, read, renew and revoke a certificate. The CSR is supplied by the caller; private keys remain outside RiverGate. |

Data sources are `rivergate_organization`, `rivergate_project`, `rivergate_environment`, `rivergate_secret`, `rivergate_secret_value`, `rivergate_kms_key`, `rivergate_certificate_authority`, and `rivergate_certificate`. Select records using `resource_id` or the documented unique `slug`/`name` selector, together with their parent IDs. `rivergate_secret_value` performs an explicit audited value read. `rivergate_secret` does so only when `include_value = true`.

Organizations are data sources because the API has no organization delete operation. KMS resource deletion disables the key and submits the API's delayed destruction request; the second-person confirmation remains a separate authorized API action and is never automated by Terraform. Destroying a CA is irreversible. Deleting a certificate resource revokes the certificate (default reason code 5).

## Example

See [examples](examples) for a complete organization → project → environment → secret/KMS → HORUS CA/certificate configuration. Certificate private keys are generated and held by the caller; Terraform receives only the CSR and the public certificate.

## Local development

```sh
go run ./cmd/terraform-provider-rivergate
go vet ./...
go build ./cmd/terraform-provider-rivergate
```

The provider uses the supported [RiverGate Go SDK](https://github.com/rivergate-dev/rivergate-sdk-go) for the HTTP API and honors its HTTPS, redirect, response-size, and bearer-token handling.

## Release

Provider binaries are built with `make build VERSION=x.y.z`. Publish signed platform archives and the Terraform Registry provider manifest/checksums for `rivergate-dev/rivergate`. Provider releases are versioned independently from the RiverGate server and other SDKs.

## License

Apache-2.0. See [LICENSE](LICENSE).
