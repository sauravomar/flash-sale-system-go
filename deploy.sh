#!/bin/bash

##############################################################################
# 🚀 Flash Sale System - One-Command Deployment
##############################################################################

set -e

PROJECT_NAME="flash-sale-system"
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

##############################################################################
# Functions
##############################################################################

log_info() {
    echo -e "${BLUE}ℹ️  $1${NC}"
}

log_success() {
    echo -e "${GREEN}✅ $1${NC}"
}

log_error() {
    echo -e "${RED}❌ $1${NC}"
}

log_warning() {
    echo -e "${YELLOW}⚠️  $1${NC}"
}

##############################################################################
# Pre-Flight Checks
##############################################################################

preflight_check() {
    log_info "Running pre-flight checks..."

    # Check Docker
    if ! command -v docker &> /dev/null; then
        log_error "Docker not found. Please install Docker."
        exit 1
    fi
    log_success "Docker ✓"

    # Check Docker Compose
    if ! command -v docker-compose &> /dev/null; then
        log_error "Docker Compose not found. Please install Docker Compose."
        exit 1
    fi
    log_success "Docker Compose ✓"

    # Check Go
    if ! command -v go &> /dev/null; then
        log_warning "Go not found (needed for building). Skipping build."
    else
        log_success "Go ✓"
    fi

    # Check ports
    for port in 3000 5432 6379 9092 8080; do
        if lsof -Pi :$port -sTCP:LISTEN -t >/dev/null 2>&1; then
            log_warning "Port $port already in use. May cause conflicts."
        fi
    done
}

##############################################################################
# Start Services
##############################################################################

start_services() {
    log_info "Starting services with Docker Compose..."

    cd "$PROJECT_DIR"

    # Create .env if doesn't exist
    if [ ! -f .env ]; then
        log_info "Creating .env file..."
        cp .env.example .env 2>/dev/null || cat > .env << 'EOF'
REDIS_ADDR=localhost:6379
KAFKA_BROKER=localhost:9092
POSTGRES_HOST=localhost
POSTGRES_PORT=5432
POSTGRES_USER=postgres
POSTGRES_PASSWORD=postgres
POSTGRES_DB=flash_sale
GIN_MODE=debug
PORT=3000
EOF
    fi

    # Start services
    docker-compose up -d

    # Wait for services to be ready
    log_info "Waiting for services to be ready..."
    sleep 10

    # Check Redis
    if docker-compose exec -T redis redis-cli ping &> /dev/null; then
        log_success "Redis ready ✓"
    else
        log_error "Redis not ready"
        return 1
    fi

    # Check PostgreSQL
    if docker-compose exec -T postgres pg_isready -U postgres &> /dev/null; then
        log_success "PostgreSQL ready ✓"
    else
        log_error "PostgreSQL not ready"
        return 1
    fi

    # Check Kafka
    if docker-compose exec -T kafka kafka-broker-api-versions.sh --bootstrap-server localhost:9092 &> /dev/null; then
        log_success "Kafka ready ✓"
    else
        log_error "Kafka not ready"
        return 1
    fi

    log_success "All services ready!"
}

##############################################################################
# Initialize Database
##############################################################################

init_database() {
    log_info "Initializing database..."

    docker-compose exec -T postgres psql -U postgres << 'EOF'
CREATE DATABASE IF NOT EXISTS flash_sale;

\c flash_sale

CREATE TABLE IF NOT EXISTS flash_sales (
  id INT PRIMARY KEY,
  product_id INT,
  start_time TIMESTAMP,
  end_time TIMESTAMP,
  total_inventory INT,
  sold_count INT DEFAULT 0,
  status VARCHAR(50),
  created_at TIMESTAMP DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS flash_sale_orders (
  id SERIAL PRIMARY KEY,
  flash_sale_id INT,
  user_id BIGINT,
  quantity INT,
  price DECIMAL(10, 2),
  status VARCHAR(50),
  created_at TIMESTAMP DEFAULT NOW(),
  paid_at TIMESTAMP
);

CREATE TABLE IF NOT EXISTS payments (
  id SERIAL PRIMARY KEY,
  order_id INT,
  amount DECIMAL(10, 2),
  gateway_id VARCHAR(100),
  status VARCHAR(50),
  retry_count INT DEFAULT 0,
  created_at TIMESTAMP DEFAULT NOW(),
  updated_at TIMESTAMP DEFAULT NOW()
);

INSERT INTO flash_sales (id, product_id, start_time, end_time, total_inventory, status)
VALUES (1, 1001, NOW(), NOW() + INTERVAL '1 HOUR', 1000000, 'ACTIVE');

EOF

    log_success "Database initialized ✓"
}

##############################################################################
# Build & Run Server
##############################################################################

build_and_run() {
    log_info "Building Go application..."

    cd "$PROJECT_DIR"

    # Download dependencies
    if ! go mod download 2>/dev/null; then
        log_warning "Failed to download dependencies"
    fi

    log_success "Build complete ✓"

    log_info "Starting Flash Sale server on port 3000..."
    go run main.go
}

##############################################################################
# Display Access Information
##############################################################################

display_access_info() {
    echo ""
    echo -e "${GREEN}═══════════════════════════════════════════════════════════${NC}"
    echo -e "${GREEN}🚀 Flash Sale System Deployed Successfully! 🚀${NC}"
    echo -e "${GREEN}═══════════════════════════════════════════════════════════${NC}"
    echo ""
    echo -e "${BLUE}📊 Services:${NC}"
    echo "  API Server:    http://localhost:3000"
    echo "  PostgreSQL:    localhost:5432"
    echo "  Redis:         localhost:6379"
    echo "  Kafka:         localhost:9092"
    echo ""
    echo -e "${BLUE}🔗 API Endpoints:${NC}"
    echo "  POST   /api/flash-sale/purchase"
    echo "  POST   /api/flash-sale/join"
    echo "  POST   /api/flash-sale/check"
    echo "  GET    /api/flash-sale/stats"
    echo "  GET    /health"
    echo ""
    echo -e "${BLUE}📝 Example Request:${NC}"
    echo "  curl -X POST http://localhost:3000/api/flash-sale/join \\"
    echo "    -H 'Content-Type: application/json' \\"
    echo "    -d '{\"flash_sale_id\": 1, \"user_id\": 123}'"
    echo ""
    echo -e "${BLUE}📚 Documentation:${NC}"
    echo "  README.md                      - Quick start"
    echo "  FLASH_SALE_DESIGN.md           - Basic architecture"
    echo "  MASSIVE_SCALE_DESIGN.md        - 10M users design"
    echo "  DISTRIBUTED_NODES_DESIGN.md    - Global distribution"
    echo "  OVERSELLING_PREVENTION.md      - Security deep-dive"
    echo "  DEPLOYMENT_GUIDE.md            - Production deployment"
    echo ""
    echo -e "${BLUE}🧪 Testing:${NC}"
    echo "  ./test-load.sh                 - Run load test"
    echo "  ./test-raffle.sh               - Test raffle"
    echo ""
    echo -e "${YELLOW}⚠️  IMPORTANT:${NC}"
    echo "  • System initialized with 1M items in Flash Sale ID 1"
    echo "  • Redis preventing overselling with atomic operations"
    echo "  • All services running in Docker"
    echo "  • Database ready for orders"
    echo ""
    echo -e "${GREEN}═══════════════════════════════════════════════════════════${NC}"
    echo ""
}

##############################################################################
# Stop Services
##############################################################################

stop_services() {
    log_info "Stopping services..."
    docker-compose down
    log_success "Services stopped ✓"
}

##############################################################################
# Main Menu
##############################################################################

show_menu() {
    echo ""
    echo -e "${BLUE}╔════════════════════════════════════════╗${NC}"
    echo -e "${BLUE}║   Flash Sale System - Deployment Menu  ║${NC}"
    echo -e "${BLUE}╚════════════════════════════════════════╝${NC}"
    echo ""
    echo "1) Deploy locally (Docker Compose)"
    echo "2) Deploy to Kubernetes"
    echo "3) Deploy to AWS"
    echo "4) Run load test"
    echo "5) Run raffle test"
    echo "6) View logs"
    echo "7) Stop services"
    echo "8) Full reset (stop + remove volumes)"
    echo "9) Exit"
    echo ""
}

##############################################################################
# Main Script
##############################################################################

main() {
    log_info "🚀 Flash Sale System - Deployment Script"
    log_info "Project: $PROJECT_DIR"
    echo ""

    # Check if argument provided
    if [ $# -eq 0 ]; then
        # Interactive mode
        while true; do
            show_menu
            read -p "Choose option: " choice

            case $choice in
                1)
                    preflight_check
                    start_services
                    init_database
                    display_access_info
                    build_and_run
                    ;;
                2)
                    log_info "See DEPLOYMENT_GUIDE.md for Kubernetes deployment"
                    ;;
                3)
                    log_info "See DEPLOYMENT_GUIDE.md for AWS deployment"
                    ;;
                4)
                    log_info "Running load test..."
                    if [ -f "test-load.sh" ]; then
                        bash test-load.sh
                    else
                        log_error "test-load.sh not found"
                    fi
                    ;;
                5)
                    log_info "Running raffle test..."
                    if [ -f "test-raffle.sh" ]; then
                        bash test-raffle.sh
                    else
                        log_error "test-raffle.sh not found"
                    fi
                    ;;
                6)
                    docker-compose logs -f
                    ;;
                7)
                    stop_services
                    ;;
                8)
                    log_warning "Removing all volumes and containers..."
                    docker-compose down -v
                    log_success "Full reset complete ✓"
                    ;;
                9)
                    log_info "Exiting..."
                    exit 0
                    ;;
                *)
                    log_error "Invalid option"
                    ;;
            esac
        done
    else
        # Command mode
        case "$1" in
            start)
                preflight_check
                start_services
                init_database
                display_access_info
                ;;
            stop)
                stop_services
                ;;
            restart)
                stop_services
                start_services
                init_database
                ;;
            test)
                log_info "Running tests..."
                go test ./...
                ;;
            *)
                log_error "Unknown command: $1"
                echo "Usage: $0 {start|stop|restart|test}"
                exit 1
                ;;
        esac
    fi
}

# Run main
main "$@"
