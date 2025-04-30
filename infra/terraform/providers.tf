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
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 4.52.0"
    }
  }

  backend "s3" {
    bucket = "ironscripture-terraform-state"
    key    = "terraform.tfstate"
    region = "us-east-1"
  }
}


variable "do_token" {
  type = string
}

# Configure the DigitalOcean Provider
provider "digitalocean" {
  token = var.do_token
}

variable "cloudflare_api_key" {
  type = string
}

provider "cloudflare" {
  api_token = var.cloudflare_api_key
}
