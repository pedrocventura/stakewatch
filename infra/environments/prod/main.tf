terraform {
  required_version = ">= 1.7"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.40"
    }
  }
}

provider "aws" {
  region = var.aws_region
}

module "networking" {
  source     = "../../modules/networking"
  aws_region = var.aws_region
}

module "rds" {
  source            = "../../modules/rds"
  vpc_id            = module.networking.vpc_id
  subnet_ids        = module.networking.private_subnet_ids
  security_group_id = module.networking.sg_rds_id
  db_password       = var.db_password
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
  source = "../../modules/cdn"
}
