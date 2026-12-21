    package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"flash-sale-system/api"
	"flash-sale-system/cache"
	"flash-sale-system/queue"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

func main() {
	// Load environment variables
	godotenv.Load()

	// Initialize Redis
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}
	redisCache := cache.NewRedisCache(redisAddr)
	defer redisCache.Close()

	// Initialize Kafka
	brokers := []string{os.Getenv("KAFKA_BROKER")}
	if brokers[0] == "" {
		brokers = []string{"localhost:9092"}
	}
	kafkaProducer := queue.NewKafkaProducer(brokers, "flash-sale-orders")
	defer kafkaProducer.Close()

	// Initialize Kafka consumer (for order processing)
	kafkaConsumer := queue.NewKafkaConsumer(brokers, "flash-sale-orders", "order-processor")
	defer kafkaConsumer.Close()

	// Initialize API handler
	handler := api.NewHandler(redisCache, kafkaProducer, 10) // Max 10 per customer

	// Setup Gin router
	router := gin.Default()

	// Add middleware
	router.Use(func(c *gin.Context) {
		c.Writer.Header().Set("Content-Type", "application/json")
		c.Next()
	})

	// Routes
	router.POST("/api/flash-sale/purchase", handler.PurchaseFlashSale)
	router.GET("/api/flash-sale/:flashSaleId/inventory", handler.GetInventory)
	router.GET("/health", handler.HealthCheck)

	// Initialize flash sale inventory (example)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	redisCache.InitializeInventory(ctx, 1, 100) // Flash sale ID 1, 100 units
	cancel()

	// Start order processor in background
	go processOrders(kafkaConsumer)

	// Create HTTP server
	srv := &http.Server{
		Addr:         ":3000",
		Handler:      router,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	// Start server in goroutine
	go func() {
		log.Printf("🚀 Server starting on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("❌ Server error: %v", err)
		}
	}()

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("⏹️ Shutting down server...")

	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("❌ Server shutdown error: %v", err)
	}

	log.Println("✅ Server stopped")
}

// processOrders processes orders from Kafka
func processOrders(consumer *queue.KafkaConsumer) {
	log.Println("📨 Order processor started")
	log.Println("⏳ Order processor listening for messages...")
}
