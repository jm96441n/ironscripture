terraform {
  required_version = ">= 1.9"
  required_providers {
    digitalocean = {
      source  = "digitalocean/digitalocean"
      version = "2.42.0"
    }
    tls = {
      source  = "hashicorp/tls"
      version = "~> 4.0"
    }
    local = {
      source  = "hashicorp/local"
      version = "~> 2.4"
    }
  }
  
  # Use same backend configuration as main terraform
  backend "s3" {
    bucket = "ironscripture-terraform-state"
    key    = "ephemeral-ssh-ci.tfstate"
    region = "us-east-1"
  }
}

variable "do_token" {
  description = "DigitalOcean API token"
  type        = string
  sensitive   = true
}

provider "digitalocean" {
  token = var.do_token
}

# Generate ED25519 SSH key pair
resource "tls_private_key" "ssh" {
  algorithm = "ED25519"
}

# Save private key to file
resource "local_file" "private_key" {
  content         = tls_private_key.ssh.private_key_openssh
  filename        = "${path.module}/id_ed25519"
  file_permission = "0600"
}

# Save public key to file
resource "local_file" "public_key" {
  content         = tls_private_key.ssh.public_key_openssh
  filename        = "${path.module}/id_ed25519.pub"
  file_permission = "0644"
}

# Add SSH key to DigitalOcean
resource "digitalocean_ssh_key" "ci_deploy" {
  name       = "ci-deploy-key-${formatdate("YYYYMMDDhhmmss", timestamp())}"
  public_key = tls_private_key.ssh.public_key_openssh
}

output "ssh_key_id" {
  value = digitalocean_ssh_key.ci_deploy.id
}

output "ssh_key_fingerprint" {
  value = digitalocean_ssh_key.ci_deploy.fingerprint
}

output "private_key_path" {
  value = local_file.private_key.filename
}