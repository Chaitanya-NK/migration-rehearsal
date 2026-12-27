output "secret_id" {
  description = "Goes into REHEARSAL_SECRET_ID."
  value       = aws_secretsmanager_secret.app.name
}
