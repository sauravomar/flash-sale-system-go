package massive

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"flash-sale-system/queue"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type MassiveHandler struct {
	kafkaProducer     *queue.KafkaProducer
	raffleProcessor   *RaffleProcessor
	maxWinners        int
	raffleWindowMinutes int
}

// NewMassiveHandler creates a handler for massive scale
func NewMassiveHandler(
	producer *queue.KafkaProducer,
	raffle *RaffleProcessor,
	maxWinners int,
) *MassiveHandler {
	return &MassiveHandler{
		kafkaProducer:       producer,
		raffleProcessor:     raffle,
		maxWinners:          maxWinners,
		raffleWindowMinutes: 1, // Run raffle every minute for demo
	}
}

// JoinSale handles joining the queue (super fast!)
func (h *MassiveHandler) JoinSale(c *gin.Context) {
	type JoinRequest struct {
		FlashSaleID int    `json:"flash_sale_id" binding:"required"`
		UserID      uint64 `json:"user_id" binding:"required"`
	}

	var req JoinRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request: " + err.Error(),
		})
		return
	}

	// Minimal validation
	if req.FlashSaleID <= 0 || req.UserID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid flash_sale_id or user_id",
		})
		return
	}

	// Create queue entry
	entry := QueueEntry{
		UserID:    req.UserID,
		Timestamp: time.Now(),
		RequestID: uuid.New().String(),
	}

	// Send to Kafka (async, non-blocking!)
	go func() {
		if err := h.kafkaProducer.SendMessage(c.Request.Context(), entry); err != nil {
			log.Printf("❌ Error sending to Kafka: %v", err)
		}
	}()

	log.Printf("✅ User %d joined raffle for sale %d (request: %s)",
		req.UserID, req.FlashSaleID, entry.RequestID)

	// Return immediately - user gets response in <10ms!
	c.JSON(http.StatusOK, gin.H{
		"status":     "queued",
		"message":    "🎰 You're in the race! Winners announced in 30 seconds",
		"request_id": entry.RequestID,
		"timestamp":  entry.Timestamp,
	})
}

// CheckStatus checks if user won
func (h *MassiveHandler) CheckStatus(c *gin.Context) {
	type StatusRequest struct {
		FlashSaleID int    `json:"flash_sale_id" binding:"required"`
		UserID      uint64 `json:"user_id" binding:"required"`
	}

	var req StatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request",
		})
		return
	}

	ctx := c.Request.Context()

	// Check if user won (bitmap lookup - instant!)
	won, err := h.raffleProcessor.IsWinner(ctx, req.FlashSaleID, req.UserID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Service error",
		})
		return
	}

	status := "WAITING"
	message := "⏳ Raffle is processing... Check back in 30 seconds"
	paymentURL := ""

	if won {
		status = "WINNER"
		message = "🎉 Congratulations! You won! Click the link to pay"
		paymentURL = fmt.Sprintf("/api/payment/checkout?user_id=%d&sale_id=%d", req.UserID, req.FlashSaleID)
	} else {
		status = "LOSER"
		message = "😢 Thank you for trying! Better luck next time"
	}

	c.JSON(http.StatusOK, gin.H{
		"status":        status,
		"message":       message,
		"payment_url":   paymentURL,
		"checked_at":    time.Now(),
	})
}

// GetStats returns current stats
func (h *MassiveHandler) GetStats(c *gin.Context) {
	flashSaleID := 1 // Default to sale 1

	ctx := c.Request.Context()

	winnerCount, err := h.raffleProcessor.GetWinnerCount(ctx, flashSaleID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to get stats",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"flash_sale_id":    flashSaleID,
		"total_items":      h.maxWinners,
		"winners_selected": winnerCount,
		"remaining":        h.maxWinners - int(winnerCount),
		"timestamp":        time.Now(),
	})
}

// ProcessPayment handles payment for winners
func (h *MassiveHandler) ProcessPayment(c *gin.Context) {
	type PaymentRequest struct {
		UserID      uint64  `json:"user_id" binding:"required"`
		FlashSaleID int     `json:"flash_sale_id" binding:"required"`
		Amount      float64 `json:"amount" binding:"required"`
	}

	var req PaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request",
		})
		return
	}

	ctx := c.Request.Context()

	// Verify user won the raffle
	won, err := h.raffleProcessor.IsWinner(ctx, req.FlashSaleID, req.UserID)
	if err != nil || !won {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "User did not win this raffle",
		})
		return
	}

	// Send payment to processor
	paymentMsg := PaymentMessage{
		Type:        "PAYMENT",
		UserID:      req.UserID,
		FlashSaleID: req.FlashSaleID,
		Amount:      req.Amount,
		Timestamp:   time.Now(),
		RequestID:   uuid.New().String(),
	}

	go func() {
		if err := h.kafkaProducer.SendMessage(context.Background(), paymentMsg); err != nil {
			log.Printf("❌ Error sending payment to Kafka: %v", err)
		}
	}()

	c.JSON(http.StatusOK, gin.H{
		"status":     "processing",
		"message":    "💳 Payment is being processed. You'll receive confirmation via email/SMS",
		"request_id": paymentMsg.RequestID,
	})
}

// PaymentMessage represents a payment to process
type PaymentMessage struct {
	Type        string    `json:"type"`
	UserID      uint64    `json:"user_id"`
	FlashSaleID int       `json:"flash_sale_id"`
	Amount      float64   `json:"amount"`
	Timestamp   time.Time `json:"timestamp"`
	RequestID   string    `json:"request_id"`
}

// HealthCheck returns server health
func (h *MassiveHandler) HealthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status": "healthy",
		"time":   time.Now(),
		"mode":   "massive_scale",
	})
}
