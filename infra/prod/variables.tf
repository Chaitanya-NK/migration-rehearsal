variable "region" {
  description = "Where everything lives."
  type        = string
  default     = "ap-south-1"
}

variable "account_id" {
  description = "The only AWS account that this may touch."
  type        = string
  default     = "940482445599"
}

variable "sender" {
  description = "The only address that may send email. Atrium has verified its domain in SES."
  type        = string
  default     = "rehearsal@chaitanya-nk.com"
}

variable "server_ip" {
  description = "The public IPv4 address of the server. Its key works from nowhere else."
  type        = string

  validation {
    condition     = can(cidrhost("${var.server_ip}/32", 0))
    error_message = "Give one IPv4 address, such as 203.0.113.7."
  }
}
