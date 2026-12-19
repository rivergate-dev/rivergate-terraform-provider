terraform {
  required_version = ">= 1.8.0"

  required_providers {
    rivergate = {
      source  = "rivergate-dev/rivergate"
      version = "~> 0.1"
    }
  }
}

provider "rivergate" {
  endpoint = var.rivergate_endpoint
}
