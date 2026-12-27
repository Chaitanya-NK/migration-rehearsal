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

variable "sso_user_name" {
  description = "Your user in IAM Identity Center."
  type        = string
  default     = "chaitanya"
}

variable "sender" {
  description = "The only address that may send email. Atrium has verified its domain in SES."
  type        = string
  default     = "rehearsal@chaitanya-nk.com"
}
