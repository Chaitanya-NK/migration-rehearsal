output "secret_id" {
  description = "Goes into REHEARSAL_SECRET_ID."
  value       = aws_secretsmanager_secret.app.name
}

output "backup_bucket" {
  description = "Goes into BACKUP_BUCKET."
  value       = aws_s3_bucket.backups.bucket
}
