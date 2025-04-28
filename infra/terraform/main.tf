// region variable
variable "region" {
  description = "The region where the resources will be created"
  type        = string
  default     = "nyc2"
}

// packer image ID variable
variable "packer_image_id" {
  description = "The ID of the Packer-built image to use"
  type        = string
}

// ssh private key
variable "ssh_private_key" {
  description = "ssh private key"
  type        = string
}

// ssh public key
variable "ssh_public_key" {
  description = "ssh public key"
  type        = string
}

data "digitalocean_image" "base_image" {
  id = var.packer_image_id
}

resource "digitalocean_droplet" "app" {
  image  = data.digitalocean_image.base_image.id
  name   = "web-1"
  region = var.region
  size   = "s-1vcpu-1gb"
  ssh_keys = [
    resource.digitalocean_ssh_key.terraform.fingerprint,
  ]


  # Wait for cloud-init to complete
  provisioner "remote-exec" {
    inline = ["echo 'Waiting for cloud-init to complete...'"]

    connection {
      type        = "ssh"
      host        = self.ipv4_address
      user        = "root"
      private_key = var.ssh_private_key
      timeout     = "2m"
    }
  }
}

resource "digitalocean_ssh_key" "terraform" {
  name       = "ssh-key"
  public_key = var.ssh_public_key
}

resource "digitalocean_domain" "default" {
  name       = "ironscripture.com"
  ip_address = digitalocean_droplet.app.ipv4_address
}

resource "digitalocean_volume" "app" {
  region                  = var.region
  name                    = "ironscripturedb"
  size                    = 5
  initial_filesystem_type = "ext4"
  description             = "volume for ironscripture db"
}


resource "digitalocean_volume_attachment" "app" {
  droplet_id = digitalocean_droplet.app.id
  volume_id  = digitalocean_volume.app.id
  depends_on = [
    digitalocean_volume.app,
    digitalocean_droplet.app
  ]
}

resource "digitalocean_project" "ironscripture" {
  name        = "Iron Scripture"
  description = "App to show verses of the day from the iron scriptures."
  purpose     = "Web Application"
  environment = "production"
  resources   = [digitalocean_droplet.app.urn, digitalocean_volume.app.urn]
  depends_on = [
    digitalocean_volume.app,
    digitalocean_droplet.app
  ]
}

# outputs.tf
output "vps_ip" {
  value = digitalocean_droplet.app.ipv4_address
}
