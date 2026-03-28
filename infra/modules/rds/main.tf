resource "aws_db_subnet_group" "main" {
  name       = "defi-analytics-${var.environment}"
  subnet_ids = var.subnet_ids

  tags = {
    Name = "defi-analytics-${var.environment}"
  }
}

resource "aws_db_instance" "main" {
  engine                 = "postgres"
  engine_version         = "16.2"
  instance_class         = "db.t3.medium"
  allocated_storage      = 20
  max_allocated_storage  = 100
  db_name                = "defi_analytics"
  username               = var.db_username
  password               = var.db_password
  multi_az               = true
  backup_retention_period = 7
  storage_encrypted      = true
  skip_final_snapshot    = false
  final_snapshot_identifier = "defi-analytics-final-${var.environment}"

  vpc_security_group_ids = [var.security_group_id]
  db_subnet_group_name   = aws_db_subnet_group.main.name

  tags = {
    Name        = "defi-analytics-${var.environment}"
    Environment = var.environment
  }
}

resource "aws_secretsmanager_secret" "db" {
  name = "defi-analytics/${var.environment}/database"

  tags = {
    Environment = var.environment
  }
}

resource "aws_secretsmanager_secret_version" "db" {
  secret_id = aws_secretsmanager_secret.db.id
  secret_string = jsonencode({
    url = "postgres://${var.db_username}:${var.db_password}@${aws_db_instance.main.endpoint}/defi_analytics?sslmode=require"
  })
}
