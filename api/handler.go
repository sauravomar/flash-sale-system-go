package api

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"flash-sale-system/cache"
	"flash-sale-system/queue"
	"flash-sale-system/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Handler struct {
	cache  *cache.RedisCache
	kafka  *queue.KafkaProducer
	maxPerCustomer int
}

// NewHandler creates a new handler
func NewHandler(c *cache.RedisCache, k *queue.KafkaProducer, maxPer int) *Handler {
	return &Handler{
		cache:          c,
		kafka:          k,
		maxPerCustomer: maxPer,
	}
}

// PurchaseFlashSale handles flash sale purchase
func (h *Handler) PurchaseFlashSale(c *gin.Context) {
	var req types.PurchaseRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, types.PurchaseResponse{
			Success: false,
			Message: "Invalid request: " + err.Error(),
		})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Atomically check limit and increment user count (using Lua script!)
	newCount, err := h.cache.CheckAndIncrementUserCount(ctx, req.UserID, req.FlashSaleID, req.Quantity, h.maxPerCustomer)
	if err != nil {
		if err.Error() == "would exceed purchase limit" {
			userCount, _ := h.cache.GetUserPurchaseCount(ctx, req.UserID, req.FlashSaleID)
			c.JSON(http.StatusBadRequest, types.PurchaseResponse{
				Success:   false,
				Message:   "Exceeded maximum purchase limit",
				Available: h.maxPerCustomer - userCount,
			})
			return
		}
		log.Printf("❌ Error checking purchase limit: %v", err)
		c.JSON(http.StatusInternalServerError, types.PurchaseResponse{
			Success: false,
			Message: "Service error",
		})
		return
	}

	// Decrement inventory atomically
	remaining, err := h.cache.DecrementInventory(ctx, req.FlashSaleID)
	if err != nil {
		// Revert the user count if inventory decrement fails
		h.cache.IncrementUserPurchaseCount(ctx, req.UserID, req.FlashSaleID, -1)
		available, _ := h.cache.GetInventory(ctx, req.FlashSaleID)
		c.JSON(http.StatusConflict, types.PurchaseResponse{
			Success:   false,
			Message:   "Sold out!",
			Available: available,
		})
		return
	}

	// Create order ID
	orderID := uuid.New().String()

	// Send to Kafka queue (async processing)
	msg := types.KafkaMessage{
		Type:    "order",
		UserID:  req.UserID,
		OrderID: req.FlashSaleID,
		Amount:  999.99 * float64(req.Quantity), // Example price
		Data:    orderID,
		Time:    time.Now(),
	}

	go func() {
		if err := h.kafka.SendMessage(context.Background(), msg); err != nil {
			log.Printf("❌ Failed to send to Kafka: %v", err)
		}
	}()

	log.Printf("✅ Order created: ID=%s, User=%d, Remaining=%d", orderID, req.UserID, remaining)

	c.JSON(http.StatusOK, types.PurchaseResponse{
		Success:   true,
		OrderID:   req.FlashSaleID,
		Message:   "Order placed successfully!",
		Available: remaining,
	})
}

// GetInventory gets current inventory
func (h *Handler) GetInventory(c *gin.Context) {
	flashSaleID := c.Param("flashSaleId")

	var id int
	if _, err := fmt.Sscanf(flashSaleID, "%d", &id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid flash sale ID"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	inventory, err := h.cache.GetInventory(ctx, id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Flash sale not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"flash_sale_id": id,
		"available":     inventory,
	})
}

// HealthCheck returns server health
func (h *Handler) HealthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status": "healthy",
		"time":   time.Now(),
	})
}
