output "alb_url" {
  value = "http://${module.ecs.alb_dns_name}"
}

output "frontend_url" {
  value = "https://${module.cdn.cloudfront_domain}"
}

output "ecr_indexer" {
  value = module.ecs.ecr_indexer_url
}

output "ecr_aggregator" {
  value = module.ecs.ecr_aggregator_url
}

output "ecr_tracker" {
  value = module.ecs.ecr_tracker_url
}
