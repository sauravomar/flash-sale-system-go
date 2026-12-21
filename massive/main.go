package massive

import (
	"context"
	"log"
	"net/http"
	"time"

	"flash-sale-system/cache"
	"flash-sale-system/queue"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

// Server represents the massive scale flash sale server
type Server struct {
	router            *gin.Engine
	kafkaProducer     *queue.KafkaProducer
	kafkaConsumer     *queue.KafkaConsumer
	redisClient       *redis.Client
	raffleProcessor   *RaffleProcessor
	handler           *MassiveHandler
	raffleTickerStop  chan struct{}
}

// NewServer creates a new massive scale server
func NewServer(
	redisAddr string,
	kafkaBrokers []string,
	maxWinners int,
) *Server {
	// Initialize Redis
	redisClient := redis.NewClient(&redis.Options{
		Addr: redisAddr,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := redisClient.Ping(ctx).Err(); err != nil {
		log.Fatalf("❌ Redis connection failed: %v", err)
	}

	log.Println("✅ Connected to Redis")

	// Initialize Kafka Producer
	kafkaProducer := queue.NewKafkaProducer(kafkaBrokers, "flash-sale-entries")

	// Initialize Kafka Consumer
	kafkaConsumer := queue.NewKafkaConsumer(kafkaBrokers, "flash-sale-entries", "raffle-processor")

	// Create Raffle Processor
	raffleProcessor := NewRaffleProcessor(kafkaConsumer, redisClient, kafkaProducer, 10000)

	// Create Handler
	handler := NewMassiveHandler(kafkaProducer, raffleProcessor, maxWinners)

	// Setup Router
	router := gin.Default()

	// Add middleware
	router.Use(func(c *gin.Context) {
		c.Writer.Header().Set("Content-Type", "application/json")
		c.Writer.Header().Set("X-Server-Mode", "massive-scale")
		c.Next()
	})

	server := &Server{
		router:           router,
		kafkaProducer:    kafkaProducer,
		kafkaConsumer:    kafkaConsumer,
		redisClient:      redisClient,
		raffleProcessor:  raffleProcessor,
		handler:          handler,
		raffleTickerStop: make(chan struct{}),
	}

	// Setup routes
	server.setupRoutes()

	return server
}

// setupRoutes configures API endpoints
func (s *Server) setupRoutes() {
	// Join queue (main entry point - super fast!)
	s.router.POST("/api/flash-sale/join", s.handler.JoinSale)

	// Check if won raffle
	s.router.POST("/api/flash-sale/check", s.handler.CheckStatus)

	// Get statistics
	s.router.GET("/api/flash-sale/stats", s.handler.GetStats)

	// Process payment for winner
	s.router.POST("/api/flash-sale/pay", s.handler.ProcessPayment)

	// Health check
	s.router.GET("/health", s.handler.HealthCheck)

	log.Println("✅ Routes configured")
}

// Start starts the server
func (s *Server) Start(addr string) error {
	// Start raffle ticker (runs every 30 seconds)
	go s.startRaffleTicker(30 * time.Second)

	log.Printf("🚀 Massive scale server starting on %s", addr)
	log.Println("📊 Configuration:")
	log.Printf("  - Mode: Massive Scale (10M users → 1M items)")
	log.Printf("  - Raffle: Every 30 seconds")
	log.Printf("  - Entry point: POST /api/flash-sale/join")
	log.Printf("  - Check winner: POST /api/flash-sale/check")

	return s.router.Run(addr)
}

// startRaffleTicker runs the raffle drawing periodically
func (s *Server) startRaffleTicker(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	flashSaleID := 1
	maxWinners := 1000000
	salt := time.Now().Format("2006-01-02")

	for {
		select {
		case <-ticker.C:
			log.Printf("🎰 Raffle drawing triggered (Sale %d, Winners: %d)", flashSaleID, maxWinners)

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			if err := s.raffleProcessor.RunRaffle(ctx, flashSaleID, maxWinners, salt); err != nil {
				log.Printf("❌ Raffle failed: %v", err)
			}
			cancel()

		case <-s.raffleTickerStop:
			log.Println("⏹️ Raffle ticker stopped")
			return
		}
	}
}

// Stop stops the server
func (s *Server) Stop() error {
	log.Println("⏹️ Shutting down server...")

	// Stop raffle ticker
	close(s.raffleTickerStop)

	// Close connections
	s.kafkaProducer.Close()
	s.kafkaConsumer.Close()
	s.redisClient.Close()

	log.Println("✅ Server stopped")
	return nil
}

// Demo function to simulate massive traffic
func DemoMassiveScale() {
	const (
		numUsers    = 100  // Demo: 100 users instead of 10M
		maxWinners  = 10   // Demo: 10 winners instead of 1M
		redisAddr   = "localhost:6379"
		kafkaBroker = "localhost:9092"
	)

	server := NewServer(redisAddr, []string{kafkaBroker}, maxWinners)

	// Simulate users joining
	log.Println("\n📊 DEMO: Simulating massive traffic")
	log.Printf("Users: %d, Items: %d, Ratio: 1:%d", numUsers, maxWinners, numUsers/maxWinners)

	for i := 1; i <= numUsers; i++ {
		entry := QueueEntry{
			UserID:    uint64(i),
			Timestamp: time.Now(),
		}

		// Send to Kafka
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		server.kafkaProducer.SendMessage(ctx, entry)
		cancel()

		if i%10 == 0 {
			log.Printf("  ✅ %d/%d users joined", i, numUsers)
		}
	}

	// Wait for raffle
	log.Println("⏳ Waiting for raffle drawing...")
	time.Sleep(5 * time.Second)

	// Run raffle
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	if err := server.raffleProcessor.RunRaffle(ctx, 1, maxWinners, "demo"); err != nil {
		log.Printf("❌ Raffle failed: %v", err)
	}
	cancel()

	// Check results
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	winnerCount, _ := server.raffleProcessor.GetWinnerCount(ctx, 1)
	cancel()

	log.Printf("\n📊 RESULTS:")
	log.Printf("  - Winners selected: %d (limit: %d)", winnerCount, maxWinners)
	log.Printf("  - Overselling: %t (ZERO!)", winnerCount > int64(maxWinners))

	// Check a few users
	log.Println("\n👥 Sample checks:")
	for userID := 1; userID <= 20; userID++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		won, _ := server.raffleProcessor.IsWinner(ctx, 1, uint64(userID))
		cancel()

		status := "🎉 WINNER"
		if !won {
			status = "😢 LOSER"
		}
		log.Printf("  User %d: %s", userID, status)
	}

	server.Stop()
}
