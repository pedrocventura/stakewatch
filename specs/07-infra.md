# Spec 07 — Infrastructure (Terraform)

## What to build

Terraform modules in `infra/` for AWS deployment. ECS Fargate for services, RDS for PostgreSQL, S3+CloudFront for frontend, Secrets Manager for credentials.

---

## File Structure

```
infra/
├── modules/
│   ├── networking/
│   │   ├── main.tf
│   │   ├── variables.tf
│   │   └── outputs.tf
│   ├── ecs/
│   │   ├── main.tf
│   │   ├── variables.tf
│   │   └── outputs.tf
│   ├── rds/
│   │   ├── main.tf
│   │   ├── variables.tf
│   │   └── outputs.tf
│   └── cdn/
│       ├── main.tf
│       ├── variables.tf
│       └── outputs.tf
└── environments/
    └── prod/
        ├── main.tf
        ├── variables.tf
        ├── outputs.tf
        └── terraform.tfvars.example
```

---

## Module: `infra/modules/networking/`

### Resources

**VPC** (`aws_vpc`):
- CIDR: `10.0.0.0/16`
- Enable DNS hostnames + DNS support

**Public subnets** (2, one per AZ):
- `10.0.1.0/24` — us-east-1a
- `10.0.2.0/24` — us-east-1b
- `map_public_ip_on_launch = true`

**Private subnets** (2, one per AZ):
- `10.0.10.0/24` — us-east-1a
- `10.0.11.0/24` — us-east-1b

**Internet Gateway** + route table for public subnets

**NAT Gateway** (1, in first public subnet) + route table for private subnets
- ECS tasks run in private subnets, need NAT to call external APIs

**Security Groups**:
- `sg_alb` — ALB: ingress 80+443 from 0.0.0.0/0, egress all
- `sg_ecs` — ECS tasks: ingress 8080+8081 from sg_alb only, egress all
- `sg_rds` — RDS: ingress 5432 from sg_ecs only

### Outputs

```hcl
output "vpc_id"              { value = aws_vpc.main.id }
output "public_subnet_ids"   { value = [aws_subnet.public_a.id, aws_subnet.public_b.id] }
output "private_subnet_ids"  { value = [aws_subnet.private_a.id, aws_subnet.private_b.id] }
output "sg_alb_id"           { value = aws_security_group.alb.id }
output "sg_ecs_id"           { value = aws_security_group.ecs.id }
output "sg_rds_id"           { value = aws_security_group.rds.id }
```

---

## Module: `infra/modules/rds/`

### Resources

**DB Subnet Group**: uses private subnet IDs from networking module

**RDS Instance** (`aws_db_instance`):
```hcl
engine               = "postgres"
engine_version       = "16.2"
instance_class       = "db.t3.medium"
allocated_storage    = 20
max_allocated_storage = 100          # auto-scaling up to 100GB
db_name              = "defi_analytics"
username             = var.db_username
password             = var.db_password  # from Secrets Manager, passed in
multi_az             = true
backup_retention_period = 7
delete_automated_backups = false
skip_final_snapshot  = false
final_snapshot_identifier = "defi-analytics-final"
storage_encrypted    = true
```

**Secrets Manager secret** (`aws_secretsmanager_secret`):
- Name: `defi-analytics/prod/database`
- Value (JSON): `{"url": "postgres://user:pass@host:5432/defi_analytics?sslmode=require"}`

### Variables

```hcl
variable "vpc_id"              {}
variable "subnet_ids"          {}  # private subnets
variable "security_group_id"   {}  # sg_rds
variable "db_username"         { default = "defi_admin" }
variable "db_password"         { sensitive = true }
```

### Outputs

```hcl
output "db_endpoint"          { value = aws_db_instance.main.endpoint }
output "db_secret_arn"        { value = aws_secretsmanager_secret.db.arn }
```

---

## Module: `infra/modules/ecs/`

### ECR Repositories (one per service)

```hcl
resource "aws_ecr_repository" "indexer"    { name = "defi-analytics/indexer" }
resource "aws_ecr_repository" "aggregator" { name = "defi-analytics/aggregator" }
resource "aws_ecr_repository" "tracker"    { name = "defi-analytics/tracker" }
```

### ECS Cluster

```hcl
resource "aws_ecs_cluster" "main" {
  name = "defi-analytics"
  setting { name = "containerInsights" value = "enabled" }
}
```

### IAM Task Role

Minimal permissions — only what tasks need:
```hcl
# Task role: can read Secrets Manager
data "aws_iam_policy_document" "task_secrets" {
  statement {
    actions   = ["secretsmanager:GetSecretValue"]
    resources = [var.db_secret_arn, var.eth_rpc_secret_arn, var.dune_secret_arn]
    # No wildcards
  }
}
```

### Secrets in Secrets Manager (referenced, not created here)

Three secrets (created outside Terraform or by a bootstrap script):
- `defi-analytics/prod/eth-rpc-url` — ETH WebSocket URL
- `defi-analytics/prod/dune-api-key` — Dune Analytics API key
- `defi-analytics/prod/database` — DATABASE_URL

### Task Definitions

**indexer** — singleton (desiredCount: 1, no auto-scaling):
```hcl
cpu    = 256   # 0.25 vCPU
memory = 512   # 512 MB

container_definitions = jsonencode([{
  name  = "indexer"
  image = "${aws_ecr_repository.indexer.repository_url}:latest"
  portMappings = [{ containerPort = 8080 }]
  environment = [
    { name = "INDEXER_WORKERS", value = "4" },
    { name = "API_PORT",        value = "8080" },
  ]
  secrets = [
    { name = "ETH_RPC_URL",    valueFrom = "${var.eth_rpc_secret_arn}:url::" },
    { name = "DATABASE_URL",   valueFrom = "${var.db_secret_arn}:url::" },
    { name = "ETHERFI_CONTRACT", value = "0x308861A430be4cce5502d0A12724771Fc6DaF216" },
  ]
  logConfiguration = {
    logDriver = "awslogs"
    options = {
      "awslogs-group"  = "/ecs/defi-analytics/indexer"
      "awslogs-region" = var.aws_region
      "awslogs-stream-prefix" = "indexer"
    }
  }
}])
```

**aggregator** — scheduled task (EventBridge rule every 5 min):
```hcl
# ECS service with desiredCount = 1 for the REST endpoints
# Separate scheduled EventBridge rule triggers a task for the fetch loop
# Or simpler: always-on service with internal ticker (already built into the service)
cpu    = 256
memory = 512
desiredCount = 1
```

**tracker** — auto-scaling:
```hcl
cpu    = 512
memory = 1024
desiredCount = 2

# Auto-scaling policy
resource "aws_appautoscaling_target" "tracker" {
  max_capacity       = 10
  min_capacity       = 2
  resource_id        = "service/${aws_ecs_cluster.main.name}/${aws_ecs_service.tracker.name}"
  scalable_dimension = "ecs:service:DesiredCount"
  service_namespace  = "ecs"
}

resource "aws_appautoscaling_policy" "tracker_cpu" {
  # target tracking: CPU > 70% → scale out
  target_tracking_scaling_policy_configuration {
    target_value = 70.0
    predefined_metric_specification {
      predefined_metric_type = "ECSServiceAverageCPUUtilization"
    }
  }
}
```

### ALB

```hcl
resource "aws_lb" "main" {
  name               = "defi-analytics-alb"
  internal           = false
  load_balancer_type = "application"
  security_groups    = [var.sg_alb_id]
  subnets            = var.public_subnet_ids
}

# Listener on port 80 (HTTPS in real prod, but 80 for portfolio)
# Path routing:
#   /v1/yields/* → target group: aggregator
#   /v1/wallets/* → target group: tracker
#   default → 404
```

### Outputs

```hcl
output "alb_dns_name"          { value = aws_lb.main.dns_name }
output "ecr_indexer_url"       { value = aws_ecr_repository.indexer.repository_url }
output "ecr_aggregator_url"    { value = aws_ecr_repository.aggregator.repository_url }
output "ecr_tracker_url"       { value = aws_ecr_repository.tracker.repository_url }
output "ecs_cluster_name"      { value = aws_ecs_cluster.main.name }
output "ecs_indexer_service"   { value = aws_ecs_service.indexer.name }
output "ecs_aggregator_service"{ value = aws_ecs_service.aggregator.name }
output "ecs_tracker_service"   { value = aws_ecs_service.tracker.name }
```

---

## Module: `infra/modules/cdn/`

### Resources

**S3 Bucket** (private, not public):
```hcl
resource "aws_s3_bucket" "frontend" {
  bucket = "defi-analytics-frontend-${var.environment}"
}

resource "aws_s3_bucket_public_access_block" "frontend" {
  # all public access blocked — CloudFront uses OAC
}
```

**CloudFront Origin Access Control** (OAC — not legacy OAI):
```hcl
resource "aws_cloudfront_origin_access_control" "frontend" {
  name = "defi-analytics-frontend-oac"
  origin_access_control_origin_type = "s3"
  signing_behavior  = "always"
  signing_protocol  = "sigv4"
}
```

**CloudFront Distribution**:
```hcl
resource "aws_cloudfront_distribution" "frontend" {
  enabled             = true
  default_root_object = "index.html"

  origin {
    domain_name              = aws_s3_bucket.frontend.bucket_regional_domain_name
    origin_id                = "S3-frontend"
    origin_access_control_id = aws_cloudfront_origin_access_control.frontend.id
  }

  default_cache_behavior {
    allowed_methods  = ["GET", "HEAD"]
    cached_methods   = ["GET", "HEAD"]
    target_origin_id = "S3-frontend"
    viewer_protocol_policy = "redirect-to-https"

    forwarded_values {
      query_string = false
      cookies { forward = "none" }
    }

    # 1 year for hashed assets
    min_ttl     = 0
    default_ttl = 3600
    max_ttl     = 86400
  }

  # React Router: serve index.html for all 404s
  custom_error_response {
    error_code         = 403
    response_code      = 200
    response_page_path = "/index.html"
  }
  custom_error_response {
    error_code         = 404
    response_code      = 200
    response_page_path = "/index.html"
  }
}
```

**S3 Bucket Policy** — allows CloudFront OAC to read:
```hcl
data "aws_iam_policy_document" "cloudfront_s3" {
  statement {
    principals { type = "Service" identifiers = ["cloudfront.amazonaws.com"] }
    actions    = ["s3:GetObject"]
    resources  = ["${aws_s3_bucket.frontend.arn}/*"]
    condition {
      test     = "StringEquals"
      variable = "AWS:SourceArn"
      values   = [aws_cloudfront_distribution.frontend.arn]
    }
  }
}
```

### Outputs

```hcl
output "cloudfront_domain"  { value = aws_cloudfront_distribution.frontend.domain_name }
output "s3_bucket_name"     { value = aws_s3_bucket.frontend.id }
output "cloudfront_id"      { value = aws_cloudfront_distribution.frontend.id }
```

---

## `infra/environments/prod/main.tf`

```hcl
terraform {
  required_version = ">= 1.7"
  required_providers {
    aws = { source = "hashicorp/aws" version = "~> 5.40" }
  }
  # Uncomment for real deployment:
  # backend "s3" {
  #   bucket = "defi-analytics-tfstate"
  #   key    = "prod/terraform.tfstate"
  #   region = "us-east-1"
  # }
}

provider "aws" {
  region = var.aws_region
}

module "networking" {
  source = "../../modules/networking"
}

module "rds" {
  source           = "../../modules/rds"
  vpc_id           = module.networking.vpc_id
  subnet_ids       = module.networking.private_subnet_ids
  security_group_id = module.networking.sg_rds_id
  db_password      = var.db_password
}

module "ecs" {
  source             = "../../modules/ecs"
  vpc_id             = module.networking.vpc_id
  public_subnet_ids  = module.networking.public_subnet_ids
  private_subnet_ids = module.networking.private_subnet_ids
  sg_alb_id          = module.networking.sg_alb_id
  sg_ecs_id          = module.networking.sg_ecs_id
  db_secret_arn      = module.rds.db_secret_arn
  aws_region         = var.aws_region
}

module "cdn" {
  source      = "../../modules/cdn"
  environment = "prod"
}
```

`infra/environments/prod/outputs.tf`:
```hcl
output "alb_url"         { value = "http://${module.ecs.alb_dns_name}" }
output "frontend_url"    { value = "https://${module.cdn.cloudfront_domain}" }
output "ecr_indexer"     { value = module.ecs.ecr_indexer_url }
output "ecr_aggregator"  { value = module.ecs.ecr_aggregator_url }
output "ecr_tracker"     { value = module.ecs.ecr_tracker_url }
```

---

## Acceptance Criteria

- [ ] `terraform fmt -check` passes on all `.tf` files
- [ ] `terraform validate` passes (with `terraform init -backend=false`)
- [ ] `terraform plan` produces a plan with no errors (requires AWS credentials)
- [ ] No IAM wildcards (`*`) in resource ARNs in task role policies
- [ ] All sensitive variables marked `sensitive = true`
- [ ] S3 bucket has all public access blocked
- [ ] CloudFront uses OAC (not legacy OAI)
- [ ] RDS has `storage_encrypted = true` and `multi_az = true`
