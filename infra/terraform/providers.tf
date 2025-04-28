terraform {
  required_version = ">= 1.9"
  required_providers {
    digitalocean = {
      source  = "digitalocean/digitalocean"
      version = "2.42.0"
    }
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }

  backend "s3" {
    bucket = "ironscripture-terraform-state"
    key    = "terraform.tfstate"
    region = "us-east-1"
    # These will be passed via CLI or environment variables
    # access_key = ""
    # secret_key = ""
  }
}


variable "do_token" {}

# Configure the DigitalOcean Provider
provider "digitalocean" {
  token = var.do_token
}
