# Spec 09 — Observability (Prometheus + Grafana)

## What to build

`observability/` — Prometheus scrape config, Grafana datasource provisioning, and three dashboard JSONs. Everything auto-loads on `docker-compose up`.

---

## File Structure

```
observability/
├── prometheus/
│   └── prometheus.yml
└── grafana/
    ├── provisioning/
    │   ├── datasources/
    │   │   └── prometheus.yml
    │   └── dashboards/
    │       └── dashboards.yml
    └── dashboards/
        ├── indexer.json
        ├── protocols.json
        └── infrastructure.json
```

---

## File: `observability/prometheus/prometheus.yml`

```yaml
global:
  scrape_interval:     15s
  evaluation_interval: 15s

scrape_configs:
  - job_name: 'indexer'
    static_configs:
      - targets: ['indexer:8080']
    metrics_path: /metrics

  - job_name: 'aggregator'
    static_configs:
      - targets: ['aggregator:8080']
    metrics_path: /metrics

  - job_name: 'tracker'
    static_configs:
      - targets: ['tracker:8081']
    metrics_path: /metrics

  - job_name: 'postgres'
    static_configs:
      - targets: ['postgres_exporter:9187']
```

---

## File: `observability/grafana/provisioning/datasources/prometheus.yml`

```yaml
apiVersion: 1

datasources:
  - name: Prometheus
    type: prometheus
    access: proxy
    url: http://prometheus:9090
    isDefault: true
    editable: false
```

---

## File: `observability/grafana/provisioning/dashboards/dashboards.yml`

```yaml
apiVersion: 1

providers:
  - name: 'DeFi Analytics'
    orgId: 1
    folder: 'DeFi Analytics'
    type: file
    disableDeletion: false
    updateIntervalSeconds: 30
    allowUiUpdates: true
    options:
      path: /var/lib/grafana/dashboards
```

---

## Dashboard 1: `observability/grafana/dashboards/indexer.json`

**Title**: "Indexer Health"
**UID**: `defi-indexer`
**Refresh**: 10s
**Time range default**: last 1 hour

Panels (in order):

1. **Stat — Events Today** (top-left)
   - Query: `increase(defi_indexer_events_total[24h])`
   - Thresholds: 0=green

2. **Stat — Current Block Lag** (top-center)
   - Query: `defi_indexer_block_lag`
   - Thresholds: 0-10=green, 10-50=yellow, 50+=red
   - Unit: `short` (blocks)

3. **Stat — WebSocket Reconnections** (top-right)
   - Query: `defi_indexer_reconnections_total`
   - Thresholds: 0=green, 1+=yellow

4. **Time series — Events per Second** (full width)
   - Query: `rate(defi_indexer_events_total[1m])`
   - Legend: `{{type}}`
   - Unit: `reqps`
   - Fill opacity: 10

5. **Time series — Block Lag over Time** (full width)
   - Query: `defi_indexer_block_lag`
   - Fill opacity: 20 (area)
   - Soft max: 50 (alert visual if exceeds)

6. **Time series — Worker Queue Size** (full width)
   - Query: `defi_indexer_worker_queue_size`
   - Thresholds: 0-80=green, 80+=red (step lines)

7. **Heatmap — Processing Latency** (full width)
   - Query: `rate(defi_indexer_processing_duration_seconds_bucket[5m])`
   - Calculate: heatmap from histogram

```json
{
  "id": null,
  "uid": "defi-indexer",
  "title": "Indexer Health",
  "tags": ["defi", "indexer"],
  "timezone": "browser",
  "refresh": "10s",
  "time": { "from": "now-1h", "to": "now" },
  "panels": [
    {
      "id": 1,
      "title": "Events Today",
      "type": "stat",
      "gridPos": { "h": 4, "w": 8, "x": 0, "y": 0 },
      "targets": [{
        "expr": "increase(defi_indexer_events_total[24h])",
        "legendFormat": "Events"
      }],
      "options": {
        "reduceOptions": { "calcs": ["lastNotNull"] },
        "colorMode": "background",
        "graphMode": "area"
      },
      "fieldConfig": {
        "defaults": {
          "thresholds": {
            "mode": "absolute",
            "steps": [{ "color": "green", "value": null }]
          }
        }
      }
    },
    {
      "id": 2,
      "title": "Block Lag",
      "type": "stat",
      "gridPos": { "h": 4, "w": 8, "x": 8, "y": 0 },
      "targets": [{ "expr": "defi_indexer_block_lag", "legendFormat": "Blocks" }],
      "fieldConfig": {
        "defaults": {
          "unit": "short",
          "thresholds": {
            "mode": "absolute",
            "steps": [
              { "color": "green",  "value": null },
              { "color": "yellow", "value": 10 },
              { "color": "red",    "value": 50 }
            ]
          }
        }
      }
    },
    {
      "id": 3,
      "title": "WebSocket Reconnections",
      "type": "stat",
      "gridPos": { "h": 4, "w": 8, "x": 16, "y": 0 },
      "targets": [{ "expr": "defi_indexer_reconnections_total", "legendFormat": "Reconnections" }],
      "fieldConfig": {
        "defaults": {
          "thresholds": {
            "mode": "absolute",
            "steps": [
              { "color": "green",  "value": null },
              { "color": "yellow", "value": 1 }
            ]
          }
        }
      }
    },
    {
      "id": 4,
      "title": "Events per Second",
      "type": "timeseries",
      "gridPos": { "h": 8, "w": 24, "x": 0, "y": 4 },
      "targets": [{
        "expr": "rate(defi_indexer_events_total[1m])",
        "legendFormat": "{{type}}"
      }],
      "fieldConfig": {
        "defaults": {
          "unit": "reqps",
          "custom": { "fillOpacity": 10 }
        }
      }
    },
    {
      "id": 5,
      "title": "Block Lag Over Time",
      "type": "timeseries",
      "gridPos": { "h": 8, "w": 24, "x": 0, "y": 12 },
      "targets": [{ "expr": "defi_indexer_block_lag", "legendFormat": "Block Lag" }],
      "fieldConfig": {
        "defaults": {
          "unit": "short",
          "custom": { "fillOpacity": 20 },
          "thresholds": {
            "mode": "absolute",
            "steps": [
              { "color": "green",  "value": null },
              { "color": "red",    "value": 50 }
            ]
          }
        }
      }
    },
    {
      "id": 6,
      "title": "Worker Queue Size",
      "type": "timeseries",
      "gridPos": { "h": 8, "w": 24, "x": 0, "y": 20 },
      "targets": [{ "expr": "defi_indexer_worker_queue_size", "legendFormat": "Queue Size" }],
      "fieldConfig": {
        "defaults": {
          "unit": "short",
          "thresholds": {
            "mode": "absolute",
            "steps": [
              { "color": "green", "value": null },
              { "color": "red",   "value": 80 }
            ]
          }
        }
      }
    }
  ],
  "schemaVersion": 39
}
```

---

## Dashboard 2: `observability/grafana/dashboards/protocols.json`

**Title**: "DeFi Yield Overview"
**UID**: `defi-protocols`
**Refresh**: 1m

Panels:

1. **Stat — Ether.fi APY** (color: `#00ff87` when highest)
   - Query: `defi_aggregator_apy_current{protocol="etherfi"}`

2. **Stat — Lido APY**
   - Query: `defi_aggregator_apy_current{protocol="lido"}`

3. **Stat — Rocket Pool APY**
   - Query: `defi_aggregator_apy_current{protocol="rocketpool"}`

4. **Bar chart — Current APY Comparison**
   - Query: `defi_aggregator_apy_current`
   - Legend: `{{protocol}}`
   - Colors: etherfi=#00ff87, lido=#3b82f6, rocketpool=#f97316

5. **Time series — APY History 7 days**
   - Query: `defi_aggregator_apy_current` (all protocols, same legend)

6. **Time series — Fetch Latency p95 per protocol**
   - Query: `histogram_quantile(0.95, rate(defi_aggregator_fetch_duration_seconds_bucket[5m]))`
   - Legend: `{{protocol}} p95`

7. **Stat — Cache Hit Rate**
   - Query: `rate(defi_aggregator_cache_hits_total[5m]) / (rate(defi_aggregator_cache_hits_total[5m]) + rate(defi_aggregator_cache_misses_total[5m]))`
   - Unit: percentunit

```json
{
  "id": null,
  "uid": "defi-protocols",
  "title": "DeFi Yield Overview",
  "tags": ["defi", "protocols"],
  "timezone": "browser",
  "refresh": "1m",
  "time": { "from": "now-7d", "to": "now" },
  "panels": [
    {
      "id": 1,
      "title": "Ether.fi APY",
      "type": "stat",
      "gridPos": { "h": 4, "w": 8, "x": 0, "y": 0 },
      "targets": [{ "expr": "defi_aggregator_apy_current{protocol=\"etherfi\"}", "legendFormat": "Ether.fi" }],
      "fieldConfig": {
        "defaults": {
          "unit": "percent",
          "thresholds": {
            "mode": "absolute",
            "steps": [{ "color": "#00ff87", "value": null }]
          }
        }
      }
    },
    {
      "id": 2,
      "title": "Lido APY",
      "type": "stat",
      "gridPos": { "h": 4, "w": 8, "x": 8, "y": 0 },
      "targets": [{ "expr": "defi_aggregator_apy_current{protocol=\"lido\"}", "legendFormat": "Lido" }],
      "fieldConfig": { "defaults": { "unit": "percent" } }
    },
    {
      "id": 3,
      "title": "Rocket Pool APY",
      "type": "stat",
      "gridPos": { "h": 4, "w": 8, "x": 16, "y": 0 },
      "targets": [{ "expr": "defi_aggregator_apy_current{protocol=\"rocketpool\"}", "legendFormat": "Rocket Pool" }],
      "fieldConfig": { "defaults": { "unit": "percent" } }
    },
    {
      "id": 4,
      "title": "Current APY Comparison",
      "type": "barchart",
      "gridPos": { "h": 8, "w": 12, "x": 0, "y": 4 },
      "targets": [{ "expr": "defi_aggregator_apy_current", "legendFormat": "{{protocol}}" }],
      "fieldConfig": { "defaults": { "unit": "percent" } }
    },
    {
      "id": 5,
      "title": "APY History",
      "type": "timeseries",
      "gridPos": { "h": 8, "w": 12, "x": 12, "y": 4 },
      "targets": [{ "expr": "defi_aggregator_apy_current", "legendFormat": "{{protocol}}" }],
      "fieldConfig": { "defaults": { "unit": "percent" } }
    },
    {
      "id": 6,
      "title": "Fetch Latency p95",
      "type": "timeseries",
      "gridPos": { "h": 8, "w": 16, "x": 0, "y": 12 },
      "targets": [{
        "expr": "histogram_quantile(0.95, rate(defi_aggregator_fetch_duration_seconds_bucket[5m]))",
        "legendFormat": "{{protocol}} p95"
      }],
      "fieldConfig": { "defaults": { "unit": "s" } }
    },
    {
      "id": 7,
      "title": "Cache Hit Rate",
      "type": "stat",
      "gridPos": { "h": 8, "w": 8, "x": 16, "y": 12 },
      "targets": [{
        "expr": "rate(defi_aggregator_cache_hits_total[5m]) / (rate(defi_aggregator_cache_hits_total[5m]) + rate(defi_aggregator_cache_misses_total[5m]))",
        "legendFormat": "Hit Rate"
      }],
      "fieldConfig": {
        "defaults": {
          "unit": "percentunit",
          "thresholds": {
            "mode": "absolute",
            "steps": [
              { "color": "red",    "value": null },
              { "color": "yellow", "value": 0.5 },
              { "color": "green",  "value": 0.8 }
            ]
          }
        }
      }
    }
  ],
  "schemaVersion": 39
}
```

---

## Dashboard 3: `observability/grafana/dashboards/infrastructure.json`

**Title**: "System Health"
**UID**: `defi-infra`
**Refresh**: 30s

Panels:

1. **Stat — Active SSE Connections**
   - Query: `defi_tracker_sse_connections_active`

2. **Stat — Wallets Tracked**
   - Query: `defi_tracker_wallets_tracked`

3. **Time series — PostgreSQL Active Connections**
   - Query: `pg_stat_activity_count{datname="defi_analytics"}`
   - Alert threshold: > 80

4. **Time series — PostgreSQL Query Duration**
   - Query: `rate(pg_stat_user_tables_n_tup_ins_total[5m])`
   - Shows insert rate as proxy for write throughput

5. **Time series — HTTP Error Rate** (per service)
   - For services that expose `gin_requests_total{status=~"5.."}`:
   - Query: `rate(gin_requests_total{status=~"5.."}[5m])`
   - Should stay at 0

6. **Stat — Events Streamed Total**
   - Query: `defi_tracker_events_streamed_total`

```json
{
  "id": null,
  "uid": "defi-infra",
  "title": "System Health",
  "tags": ["defi", "infrastructure"],
  "timezone": "browser",
  "refresh": "30s",
  "time": { "from": "now-3h", "to": "now" },
  "panels": [
    {
      "id": 1,
      "title": "Active SSE Connections",
      "type": "stat",
      "gridPos": { "h": 4, "w": 6, "x": 0, "y": 0 },
      "targets": [{ "expr": "defi_tracker_sse_connections_active", "legendFormat": "Active" }],
      "fieldConfig": {
        "defaults": {
          "thresholds": {
            "mode": "absolute",
            "steps": [{ "color": "green", "value": null }]
          }
        }
      }
    },
    {
      "id": 2,
      "title": "Wallets Tracked",
      "type": "stat",
      "gridPos": { "h": 4, "w": 6, "x": 6, "y": 0 },
      "targets": [{ "expr": "defi_tracker_wallets_tracked", "legendFormat": "Wallets" }],
      "fieldConfig": { "defaults": { "thresholds": { "mode": "absolute", "steps": [{ "color": "green", "value": null }] } } }
    },
    {
      "id": 3,
      "title": "Events Streamed Total",
      "type": "stat",
      "gridPos": { "h": 4, "w": 6, "x": 12, "y": 0 },
      "targets": [{ "expr": "defi_tracker_events_streamed_total", "legendFormat": "Events" }],
      "fieldConfig": { "defaults": { "thresholds": { "mode": "absolute", "steps": [{ "color": "green", "value": null }] } } }
    },
    {
      "id": 4,
      "title": "Indexer Reconnections",
      "type": "stat",
      "gridPos": { "h": 4, "w": 6, "x": 18, "y": 0 },
      "targets": [{ "expr": "defi_indexer_reconnections_total", "legendFormat": "Reconnections" }],
      "fieldConfig": {
        "defaults": {
          "thresholds": {
            "mode": "absolute",
            "steps": [
              { "color": "green",  "value": null },
              { "color": "yellow", "value": 1 },
              { "color": "red",    "value": 5 }
            ]
          }
        }
      }
    },
    {
      "id": 5,
      "title": "PostgreSQL Active Connections",
      "type": "timeseries",
      "gridPos": { "h": 8, "w": 12, "x": 0, "y": 4 },
      "targets": [{
        "expr": "pg_stat_activity_count",
        "legendFormat": "Active Connections"
      }],
      "fieldConfig": {
        "defaults": {
          "unit": "short",
          "thresholds": {
            "mode": "absolute",
            "steps": [
              { "color": "green", "value": null },
              { "color": "red",   "value": 80 }
            ]
          }
        }
      }
    },
    {
      "id": 6,
      "title": "DB Insert Rate (staking_events)",
      "type": "timeseries",
      "gridPos": { "h": 8, "w": 12, "x": 12, "y": 4 },
      "targets": [{
        "expr": "rate(pg_stat_user_tables_n_tup_ins_total{relname=\"staking_events\"}[1m])",
        "legendFormat": "Inserts/s"
      }],
      "fieldConfig": { "defaults": { "unit": "reqps" } }
    }
  ],
  "schemaVersion": 39
}
```

---

## Acceptance Criteria

- [ ] `docker-compose up` starts prometheus and grafana without errors
- [ ] Grafana at `http://localhost:3001` loads automatically with `admin/admin`
- [ ] All three dashboards appear under the "DeFi Analytics" folder
- [ ] Prometheus datasource is pre-configured and shows green status
- [ ] Prometheus at `http://localhost:9090` shows all 4 scrape targets as UP (after backend starts)
- [ ] `postgres_exporter` at `http://localhost:9187/metrics` returns PostgreSQL metrics
- [ ] Dashboard panels show "No data" instead of errors when services are down (graceful)
