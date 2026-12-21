# 🚀 Deployment Guide - Flash Sale System

## 📋 Pre-Deployment Checklist

```
Infrastructure:
├─ [ ] AWS/GCP/Azure account
├─ [ ] 3 regions selected (us-west, eu-central, asia-east)
├─ [ ] VPC setup per region
├─ [ ] Security groups configured
└─ [ ] SSL certificates ready

Services:
├─ [ ] Docker images built
├─ [ ] Kubernetes manifests ready
├─ [ ] Database migrations tested
├─ [ ] Load balancer configured
└─ [ ] Monitoring stack setup

Team:
├─ [ ] DevOps engineer: Infrastructure
├─ [ ] Backend engineer: Services
├─ [ ] DBA: Database replication
├─ [ ] On-call: Incident response
└─ [ ] Product: Monitoring dashboards
```

---

## 🏗️ Phase 1: Infrastructure Setup

### Docker Compose (Local Development)

```bash
# Navigate to project
cd /Users/sauravo/workspace/flash-sale-system-go

# Start all services
docker-compose up -d

# Verify services
docker-compose ps

# Should show:
# postgres    - UP
# redis       - UP
# zookeeper   - UP
# kafka       - UP
```

### AWS Deployment (Production)

```bash
# Create EC2 instances per region

# US-WEST (us-west-2a)
aws ec2 run-instances \
  --region us-west-2 \
  --image-id ami-0c55b159cbfafe1f0 \
  --count 50 \
  --instance-type t3.large \
  --tag-specifications 'ResourceType=instance,Tags=[{Key=Name,Value=api-server-us-west}]'

# EU-CENTRAL (eu-central-1a)
aws ec2 run-instances \
  --region eu-central-1 \
  --image-id ami-0a1ee2fb28fe05df3 \
  --count 30 \
  --instance-type t3.large \
  --tag-specifications 'ResourceType=instance,Tags=[{Key=Name,Value=api-server-eu}]'

# ASIA-EAST (ap-southeast-1a)
aws ec2 run-instances \
  --region ap-southeast-1 \
  --image-id ami-0c5aab33461887b51 \
  --count 20 \
  --instance-type t3.large \
  --tag-specifications 'ResourceType=instance,Tags=[{Key=Name,Value=api-server-asia}]'

# Verify instances
aws ec2 describe-instances --region us-west-2 --query 'Reservations[*].Instances[*].PublicIpAddress'
```

---

## 📦 Phase 2: Service Deployment

### Build Docker Images

```bash
# Build API server image
docker build -t flash-sale-api:latest .
docker push 123456789.dkr.ecr.us-west-2.amazonaws.com/flash-sale-api:latest

# Build Raffle processor image
docker build -f Dockerfile.raffle -t flash-sale-raffle:latest .
docker push 123456789.dkr.ecr.us-west-2.amazonaws.com/flash-sale-raffle:latest

# Build Payment processor image
docker build -f Dockerfile.payment -t flash-sale-payment:latest .
docker push 123456789.dkr.ecr.us-west-2.amazonaws.com/flash-sale-payment:latest
```

### Deploy to Kubernetes

```yaml
# deploy-api-server.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: flash-sale-api
  namespace: default
spec:
  replicas: 50  # US-WEST: 50 instances
  selector:
    matchLabels:
      app: flash-sale-api
  template:
    metadata:
      labels:
        app: flash-sale-api
    spec:
      containers:
      - name: api
        image: flash-sale-api:latest
        ports:
        - containerPort: 3000
        env:
        - name: REDIS_ADDR
          value: redis-primary.default:6379
        - name: KAFKA_BROKER
          value: kafka-broker-1:9092
        resources:
          requests:
            memory: "256Mi"
            cpu: "500m"
          limits:
            memory: "512Mi"
            cpu: "1000m"
        livenessProbe:
          httpGet:
            path: /health
            port: 3000
          initialDelaySeconds: 10
          periodSeconds: 10
        readinessProbe:
          httpGet:
            path: /health
            port: 3000
          initialDelaySeconds: 5
          periodSeconds: 5
---
apiVersion: v1
kind: Service
metadata:
  name: flash-sale-api-service
spec:
  type: LoadBalancer
  selector:
    app: flash-sale-api
  ports:
  - protocol: TCP
    port: 80
    targetPort: 3000
---
# deploy-raffle.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: flash-sale-raffle
  namespace: default
spec:
  replicas: 5  # 5 raffle nodes (1 leader + 4 standbys)
  selector:
    matchLabels:
      app: flash-sale-raffle
  template:
    metadata:
      labels:
        app: flash-sale-raffle
    spec:
      containers:
      - name: raffle
        image: flash-sale-raffle:latest
        env:
        - name: REDIS_ADDR
          value: redis-primary.default:6379
        - name: KAFKA_BROKER
          value: kafka-broker-1:9092
        - name: NODE_ID
          valueFrom:
            fieldRef:
              fieldPath: metadata.name
        resources:
          requests:
            memory: "512Mi"
            cpu: "1000m"
          limits:
            memory: "1Gi"
            cpu: "2000m"
      affinity:
        podAntiAffinity:
          preferredDuringSchedulingIgnoredDuringExecution:
          - weight: 100
            podAffinityTerm:
              labelSelector:
                matchExpressions:
                - key: app
                  operator: In
                  values:
                  - flash-sale-raffle
              topologyKey: kubernetes.io/hostname
---
# deploy-payment.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: flash-sale-payment
  namespace: default
spec:
  replicas: 10  # 10 payment processors
  selector:
    matchLabels:
      app: flash-sale-payment
  template:
    metadata:
      labels:
        app: flash-sale-payment
    spec:
      containers:
      - name: payment
        image: flash-sale-payment:latest
        env:
        - name: KAFKA_BROKER
          value: kafka-broker-1:9092
        - name: PAYMENT_GATEWAY_URL
          value: https://payment-api.example.com
        - name: PAYMENT_GATEWAY_KEY
          valueFrom:
            secretKeyRef:
              name: payment-secrets
              key: api-key
        resources:
          requests:
            memory: "256Mi"
            cpu: "500m"
          limits:
            memory: "512Mi"
            cpu: "1000m"
```

Deploy to Kubernetes:

```bash
# US-WEST deployment
kubectl apply -f deploy-api-server.yaml -n us-west --context=us-west-k8s
kubectl apply -f deploy-raffle.yaml -n us-west --context=us-west-k8s
kubectl apply -f deploy-payment.yaml -n us-west --context=us-west-k8s

# EU-CENTRAL deployment
kubectl apply -f deploy-api-server.yaml -n eu-central --context=eu-central-k8s
kubectl apply -f deploy-raffle.yaml -n eu-central --context=eu-central-k8s
kubectl apply -f deploy-payment.yaml -n eu-central --context=eu-central-k8s

# ASIA-EAST deployment
kubectl apply -f deploy-api-server.yaml -n asia-east --context=asia-east-k8s
kubectl apply -f deploy-raffle.yaml -n asia-east --context=asia-east-k8s
kubectl apply -f deploy-payment.yaml -n asia-east --context=asia-east-k8s

# Verify deployments
kubectl get deployments -n us-west
kubectl get pods -n us-west
```

---

## 🗄️ Phase 3: Database Setup

### PostgreSQL Primary + Replicas

```bash
# Create PostgreSQL primary (US-WEST)
aws rds create-db-instance \
  --db-instance-identifier flash-sale-primary \
  --db-instance-class db.r5.2xlarge \
  --engine postgres \
  --master-username postgres \
  --master-user-password $(openssl rand -base64 32) \
  --allocated-storage 1000 \
  --backup-retention-period 30 \
  --multi-az \
  --region us-west-2

# Create read replicas
# EU-CENTRAL replica
aws rds create-db-instance-read-replica \
  --db-instance-identifier flash-sale-replica-eu \
  --source-db-instance-identifier arn:aws:rds:us-west-2:123456789:db:flash-sale-primary \
  --db-instance-class db.r5.2xlarge \
  --region eu-central-1

# ASIA-EAST replica
aws rds create-db-instance-read-replica \
  --db-instance-identifier flash-sale-replica-asia \
  --source-db-instance-identifier arn:aws:rds:us-west-2:123456789:db:flash-sale-primary \
  --db-instance-class db.r5.2xlarge \
  --region ap-southeast-1

# Wait for replicas to sync
sleep 300

# Run migrations
psql -h flash-sale-primary.xxxxx.us-west-2.rds.amazonaws.com -U postgres << 'EOF'
CREATE TABLE flash_sales (
  id INT PRIMARY KEY,
  product_id INT,
  start_time TIMESTAMP,
  end_time TIMESTAMP,
  total_inventory INT,
  sold_count INT DEFAULT 0,
  status VARCHAR(50),
  created_at TIMESTAMP DEFAULT NOW()
);

CREATE TABLE flash_sale_orders (
  id SERIAL PRIMARY KEY,
  flash_sale_id INT,
  user_id INT,
  quantity INT,
  price DECIMAL(10, 2),
  status VARCHAR(50),
  created_at TIMESTAMP DEFAULT NOW(),
  paid_at TIMESTAMP,
  INDEX (user_id),
  INDEX (flash_sale_id),
  INDEX (status)
);

CREATE TABLE payments (
  id SERIAL PRIMARY KEY,
  order_id INT,
  amount DECIMAL(10, 2),
  gateway_id VARCHAR(100),
  status VARCHAR(50),
  retry_count INT DEFAULT 0,
  created_at TIMESTAMP DEFAULT NOW(),
  updated_at TIMESTAMP DEFAULT NOW(),
  INDEX (order_id),
  INDEX (status)
);

-- Insert test flash sale
INSERT INTO flash_sales (id, product_id, start_time, end_time, total_inventory, status)
VALUES (1, 1001, NOW(), NOW() + INTERVAL 1 HOUR, 1000000, 'ACTIVE');
EOF

# Verify data replicated
psql -h flash-sale-replica-eu.xxxxx.eu-central-1.rds.amazonaws.com -U postgres \
  -c "SELECT COUNT(*) FROM flash_sales;"
```

---

## 📊 Phase 4: Redis & Kafka Setup

### Redis Cluster

```bash
# Create Redis primary (US-WEST)
aws elasticache create-replication-group \
  --replication-group-description "Flash Sale Redis" \
  --engine redis \
  --engine-version 7.0 \
  --cache-node-type cache.r6g.xlarge \
  --num-cache-clusters 1 \
  --automatic-failover-enabled \
  --region us-west-2

# Create Redis replicas in other regions (read-only)
aws elasticache create-replication-group \
  --replication-group-description "Flash Sale Redis Replica EU" \
  --engine redis \
  --cache-node-type cache.r6g.xlarge \
  --num-cache-clusters 1 \
  --region eu-central-1

aws elasticache create-replication-group \
  --replication-group-description "Flash Sale Redis Replica Asia" \
  --engine redis \
  --cache-node-type cache.r6g.xlarge \
  --num-cache-clusters 1 \
  --region ap-southeast-1
```

### Kafka Cluster

```bash
# Create MSK (Managed Streaming for Kafka) cluster
aws kafka create-cluster \
  --cluster-name flash-sale-kafka \
  --kafka-version 3.4.1 \
  --number-of-broker-nodes 10 \
  --broker-node-group-info \
    InstanceType=kafka.m5.large,\
    StorageInfo={EbsStorageInfo={VolumeSize=1000}} \
  --region us-west-2

# Create topics
aws kafka create-topic \
  --cluster-arn arn:aws:kafka:us-west-2:123456789:cluster/flash-sale-kafka/xxxxx \
  --topic-name flash-sale-entries \
  --partitions 10 \
  --replication-factor 2

aws kafka create-topic \
  --cluster-arn arn:aws:kafka:us-west-2:123456789:cluster/flash-sale-kafka/xxxxx \
  --topic-name flash-sale-payments \
  --partitions 10 \
  --replication-factor 2

aws kafka create-topic \
  --cluster-arn arn:aws:kafka:us-west-2:123456789:cluster/flash-sale-kafka/xxxxx \
  --topic-name flash-sale-notifications \
  --partitions 10 \
  --replication-factor 2
```

---

## 🧪 Phase 5: Testing

### Load Testing

```bash
# Install Apache Bench
brew install httpd

# Test single server (baseline)
ab -n 10000 -c 100 -p request.json \
  -T application/json \
  http://localhost:3000/api/flash-sale/join

# Test load balancer (all servers)
ab -n 100000 -c 1000 -p request.json \
  -T application/json \
  http://load-balancer.us-west-2.aws.com/api/flash-sale/join

# Using k6 for distributed load testing
cat > load-test.js << 'EOF'
import http from 'k6/http';
import { check } from 'k6';

export let options = {
  stages: [
    { duration: '30s', target: 100000 },   // Ramp to 100K
    { duration: '1m30s', target: 1000000 }, // Ramp to 1M
    { duration: '30s', target: 0 },        // Ramp down
  ],
};

export default function () {
  let payload = JSON.stringify({
    flash_sale_id: 1,
    user_id: Math.floor(Math.random() * 10000000),
    quantity: 1,
  });

  let params = {
    headers: {
      'Content-Type': 'application/json',
    },
  };

  let res = http.post('http://load-balancer.us-west-2.aws.com/api/flash-sale/join', payload, params);
  check(res, {
    'status is 200': (r) => r.status === 200,
    'response time < 100ms': (r) => r.timings.duration < 100,
  });
}
EOF

# Run distributed load test
k6 run --vus 1000 --duration 120s load-test.js
```

### Raffle Testing

```bash
# Simulate raffle with test data
cat > test-raffle.sh << 'EOF'
#!/bin/bash

echo "🎰 Testing Raffle System"

# 1. Generate 100K test entries
echo "📝 Generating 100K test entries..."
for i in {1..100000}; do
  echo "{\"user_id\": $i, \"timestamp\": $(date +%s)}" >> /tmp/test-entries.txt
done

# 2. Send to Kafka
echo "📨 Sending to Kafka..."
cat /tmp/test-entries.txt | \
  kafka-console-producer.sh \
    --bootstrap-server kafka:9092 \
    --topic flash-sale-entries

# 3. Run raffle
echo "🎲 Running raffle..."
curl -X POST http://localhost:8000/api/raffle/run \
  -H "Content-Type: application/json" \
  -d '{"flash_sale_id": 1, "max_winners": 1000}'

# 4. Check results
echo "✅ Checking results..."
curl http://localhost:8000/api/raffle/stats

# 5. Verify no overselling
WINNER_COUNT=$(redis-cli BITCOUNT winners:bitmap)
echo "Winner count: $WINNER_COUNT (should be <= 1000)"

if [ $WINNER_COUNT -le 1000 ]; then
  echo "✅ NO OVERSELLING!"
else
  echo "❌ OVERSELLING DETECTED!"
  exit 1
fi
EOF

chmod +x test-raffle.sh
./test-raffle.sh
```

---

## 📡 Phase 6: Monitoring

### Prometheus & Grafana

```yaml
# prometheus.yml
global:
  scrape_interval: 15s

scrape_configs:
  - job_name: 'flash-sale-api'
    static_configs:
      - targets: ['api-server:9090']

  - job_name: 'flash-sale-raffle'
    static_configs:
      - targets: ['raffle-processor:9090']

  - job_name: 'redis'
    static_configs:
      - targets: ['redis:6379']

  - job_name: 'kafka'
    static_configs:
      - targets: ['kafka:9999']

  - job_name: 'postgresql'
    static_configs:
      - targets: ['postgres:5432']
```

```bash
# Start Prometheus
docker run -d \
  -p 9090:9090 \
  -v $(pwd)/prometheus.yml:/etc/prometheus/prometheus.yml \
  prom/prometheus

# Start Grafana
docker run -d \
  -p 3001:3000 \
  -e GF_SECURITY_ADMIN_PASSWORD=admin \
  grafana/grafana

# Access Grafana
# http://localhost:3001
# Login: admin/admin
```

### Key Metrics to Monitor

```
Requests Per Second:
├─ Current: /api/metrics#requests_per_second
├─ Alert if < 500K (capacity issue)
└─ Alert if > 2M (overload)

API Latency (p99):
├─ Current: /api/metrics#latency_p99
├─ Alert if > 200ms
└─ Alert if > 500ms (critical)

Raffle Processing:
├─ Raffle duration: /raffle/metrics#duration
├─ Winners selected: /raffle/metrics#winners_count
├─ Alert if overselling detected
└─ Alert if duration > 60s

Database:
├─ Write latency: /db/metrics#write_latency
├─ Replication lag: /db/metrics#replication_lag
├─ Alert if replication lag > 5s
└─ Alert if writes failing

Kafka:
├─ Consumer lag: /kafka/metrics#consumer_lag
├─ Message throughput: /kafka/metrics#throughput
├─ Alert if lag > 10M messages
└─ Alert if any broker down

Payment:
├─ Success rate: /payment/metrics#success_rate
├─ Processing time: /payment/metrics#processing_time
├─ Alert if success rate < 95%
└─ Alert if processing time > 60s
```

---

## 🚀 Phase 7: Pre-Launch Checklist

```
48 Hours Before:
├─ [ ] All services deployed
├─ [ ] Load test passed (1M req/sec)
├─ [ ] Raffle test passed (1M entries)
├─ [ ] Database failover tested
├─ [ ] Monitoring all green
├─ [ ] Runbook reviewed
├─ [ ] On-call trained
└─ [ ] Team ready

24 Hours Before:
├─ [ ] Final infrastructure check
├─ [ ] All alerts configured
├─ [ ] Backup systems verified
├─ [ ] Payment gateway connected
├─ [ ] Notification system ready
├─ [ ] Security audit complete
└─ [ ] Final load test

1 Hour Before:
├─ [ ] Team in war room
├─ [ ] Monitoring dashboards up
├─ [ ] Incident response ready
├─ [ ] Database optimized
├─ [ ] Cache warmed
├─ [ ] Kafka partitions balanced
└─ [ ] Final health check
```

---

## 🎯 Launch Procedure

### Soft Launch (1% Traffic - 100K Users)

```bash
# Step 1: Enable soft launch
kubectl set env deployment/flash-sale-api \
  SOFT_LAUNCH=true \
  SOFT_LAUNCH_PERCENTAGE=1 \
  -n us-west

# Step 2: Monitor closely
watch -n 1 'kubectl logs -l app=flash-sale-api -n us-west | tail -20'

# Step 3: Check metrics
curl http://localhost:9090/api/v1/query?query=requests_per_second

# Expected: ~100K req/sec (1% of 10M)
# Latency: < 50ms p99
# Errors: < 0.1%

# Step 4: If green, proceed
sleep 300  # Wait 5 minutes
```

### Gradual Ramp-Up

```bash
# Phase 1: 5% traffic (500K users)
kubectl set env deployment/flash-sale-api \
  SOFT_LAUNCH_PERCENTAGE=5 \
  -n us-west
sleep 300

# Phase 2: 25% traffic (2.5M users)
kubectl set env deployment/flash-sale-api \
  SOFT_LAUNCH_PERCENTAGE=25 \
  -n us-west
sleep 300

# Phase 3: 50% traffic (5M users)
kubectl set env deployment/flash-sale-api \
  SOFT_LAUNCH_PERCENTAGE=50 \
  -n us-west
sleep 300

# Phase 4: 100% traffic (10M users!)
kubectl set env deployment/flash-sale-api \
  SOFT_LAUNCH_PERCENTAGE=100 \
  -n us-west
```

### Full Launch

```bash
# Remove soft launch flag
kubectl set env deployment/flash-sale-api \
  SOFT_LAUNCH=false \
  -n us-west

# Monitor all metrics
watch -n 1 'curl -s http://localhost:9090/api/v1/query?query=requests_per_second'

# Expected metrics:
# Requests: 10M req/sec
# Latency p99: < 100ms
# Errors: < 0.01%
# API Availability: > 99.9%
# Raffle Duration: 30-60s
# Winners: Exactly 1M
# Overselling: 0

echo "🎉 LAUNCH SUCCESSFUL! 🎉"
```

---

## 🎓 Deployment Commands Summary

```bash
# Build
docker build -t flash-sale-api:latest .
docker push <registry>/flash-sale-api:latest

# Deploy
kubectl apply -f deploy-api-server.yaml
kubectl apply -f deploy-raffle.yaml
kubectl apply -f deploy-payment.yaml

# Scale
kubectl scale deployment flash-sale-api --replicas=100

# Monitor
kubectl logs -f deployment/flash-sale-api
kubectl top pods -n default

# Rollback (if needed)
kubectl rollout undo deployment/flash-sale-api

# Delete
kubectl delete deployment flash-sale-api
```

---

## ✅ Post-Launch

```
Monitoring:
├─ [ ] Dashboards live
├─ [ ] Alerts configured
├─ [ ] On-call rotation active
└─ [ ] Incident response ready

Optimization:
├─ [ ] Analyze performance
├─ [ ] Fine-tune cache
├─ [ ] Optimize database queries
└─ [ ] Adjust Kafka partitions

Success Metrics:
├─ ✅ 10M users handled
├─ ✅ 1M items sold
├─ ✅ 0 overselling
├─ ✅ < 100ms latency
├─ ✅ 99.9%+ availability
└─ ✅ $$$$$$ revenue 🎉
```

---

## 🚨 Emergency Procedures

### If Overselling Detected

```bash
# IMMEDIATE: Stop raffle
kubectl delete pod -l app=flash-sale-raffle

# Check damage
redis-cli BITCOUNT winners:bitmap

# If overselling:
# 1. Notify payment to pause
# 2. Manual winner recount
# 3. Determine actual winners
# 4. Refund overage
# 5. Post mortem
```

### If Region Down

```bash
# Failover to other regions
kubectl drain node region-1-master
kubectl delete pod -l region=region-1

# Services auto-failover to remaining regions
# Monitor convergence
kubectl get pods -o wide

# When recovered
kubectl uncordon node region-1-master
```

This is **production-grade deployment** ready to launch! 🚀✨
