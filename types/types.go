package types

import "time"

// FlashSale represents a flash sale
type FlashSale struct {
	ID               int       `json:"id"`
	ProductID        int       `json:"product_id"`
	ProductName      string    `json:"product_name"`
	Price            float64   `json:"price"`
	TotalInventory   int       `json:"total_inventory"`
	SoldCount        int       `json:"sold_count"`
	Status           string    `json:"status"` // UPCOMING, ACTIVE, ENDED
	StartTime        time.Time `json:"start_time"`
	EndTime          time.Time `json:"end_time"`
	MaxPerCustomer   int       `json:"max_per_customer"`
	CreatedAt        time.Time `json:"created_at"`
}

// Order represents a flash sale order
type Order struct {
	ID             int       `json:"id"`
	FlashSaleID    int       `json:"flash_sale_id"`
	UserID         int       `json:"user_id"`
	Quantity       int       `json:"quantity"`
	Price          float64   `json:"price"`
	TotalAmount    float64   `json:"total_amount"`
	Status         string    `json:"status"` // PENDING, PAID, FAILED, REFUNDED
	PaymentStatus  string    `json:"payment_status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// PurchaseRequest is the request to purchase
type PurchaseRequest struct {
	FlashSaleID int `json:"flash_sale_id" binding:"required"`
	UserID      int `json:"user_id" binding:"required"`
	Quantity    int `json:"quantity" binding:"required,min=1"`
}

// PurchaseResponse is the response after purchase
type PurchaseResponse struct {
	Success   bool   `json:"success"`
	OrderID   int    `json:"order_id,omitempty"`
	Message   string `json:"message"`
	Available int    `json:"available,omitempty"`
}

// KafkaMessage represents a message to be sent to Kafka
type KafkaMessage struct {
	Type    string    `json:"type"` // "order", "payment", "notification"
	OrderID int       `json:"order_id"`
	UserID  int       `json:"user_id"`
	Amount  float64   `json:"amount"`
	Data    string    `json:"data"`
	Time    time.Time `json:"time"`
}

// InventorySnapshot represents inventory at a point in time
type InventorySnapshot struct {
	FlashSaleID int   `json:"flash_sale_id"`
	Total       int   `json:"total"`
	Sold        int   `json:"sold"`
	Available   int   `json:"available"`
	Timestamp   int64 `json:"timestamp"`
}
