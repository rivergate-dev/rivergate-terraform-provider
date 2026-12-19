variable "rivergate_endpoint" {
  type        = string
  description = "RiverGate API origin. Prefer setting RIVERGATE_ENDPOINT outside Terraform configuration."
  default     = "https://rivergate.example.com"
}

variable "organization_id" {
  type        = string
  description = "Existing RiverGate organization ID or slug."
}

variable "secret_value" {
  type        = string
  sensitive   = true
  description = "Secret value; Terraform state must use encrypted remote storage with strict access controls."
}

variable "certificate_csr_pem" {
  type        = string
  description = "CSR for a caller-generated private key. Keep the private key out of Terraform state."
}
