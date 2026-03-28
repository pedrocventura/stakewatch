output "alb_dns_name" {
  value = aws_lb.main.dns_name
}

output "ecr_indexer_url" {
  value = aws_ecr_repository.indexer.repository_url
}

output "ecr_aggregator_url" {
  value = aws_ecr_repository.aggregator.repository_url
}

output "ecr_tracker_url" {
  value = aws_ecr_repository.tracker.repository_url
}

output "ecs_cluster_name" {
  value = aws_ecs_cluster.main.name
}
