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

// We're using Ansible to manage SSH keys now, so this variable is no longer needed
// Keeping it for now to avoid breaking existing state, but it's not used

// SSH private key for remote-exec
variable "ssh_private_key_path" {
  description = "Path to the SSH private key for remote-exec"
  type        = string
  default     = "~/.ssh/id_ed25519"
}


data "digitalocean_image" "base_image" {
  id = var.packer_image_id
}

resource "digitalocean_droplet" "app" {
  image  = data.digitalocean_image.base_image.id
  name   = "ironscripture-1"
  region = var.region
  size   = "s-1vcpu-1gb"
  ssh_keys = [
    data.digitalocean_ssh_key.terraform.id
  ]


  # Wait for cloud-init to complete
  provisioner "remote-exec" {
    inline = ["echo 'Waiting for cloud-init to complete...'"]

    connection {
      type        = "ssh"
      host        = self.ipv4_address
      user        = "root"
      private_key = file(var.ssh_private_key_path)
      timeout     = "2m"
    }
  }
}

data "digitalocean_ssh_key" "terraform" {
  name = "iron-ssh"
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

resource "cloudflare_record" "apex" {
  value   = digitalocean_droplet.app.ipv4_address
  name    = "ironscripture.com"
  ttl     = 3600
  type    = "A"
  proxied = false
  zone_id = "023e105f4ecef8ad9ca31a8372d0c353"
}


resource "cloudflare_record" "www" {
  name    = "www"
  type    = "CNAME"
  ttl     = 1
  proxied = false
  value   = "ironscripture.com"
  zone_id = "023e105f4ecef8ad9ca31a8372d0c353"
}

resource "cloudflare_record" "alexians" {
  name    = "alexians"
  type    = "NS"
  ttl     = 300
  proxied = false
  value   = "alexia.ns.cloudflare.com"
  zone_id = "023e105f4ecef8ad9ca31a8372d0c353"
}

resource "cloudflare_record" "claytonns" {
  name    = "claytonns"
  type    = "NS"
  ttl     = 300
  proxied = false
  value   = "clayton.ns.cloudflare.com"
  zone_id = "023e105f4ecef8ad9ca31a8372d0c353"
}

# outputs.tf
output "vps_ip" {
  value = digitalocean_droplet.app.ipv4_address
}
