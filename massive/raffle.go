package massive

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"log"
	"sort"
	"time"

	"flash-sale-system/queue"
	"github.com/go-redis/redis/v8"
)

type QueueEntry struct {
	UserID    uint64    `json:"user_id"`
	Timestamp time.Time `json:"timestamp"`
	RequestID string    `json:"request_id"`
}

type Contender struct {
	UserID uint64
	Score  uint64
}

type RaffleProcessor struct {
	kafkaConsumer *queue.KafkaConsumer
	redisClient   *redis.Client
	kafkaProducer *queue.KafkaProducer
	batchSize     int
}

// NewRaffleProcessor creates a new raffle processor
func NewRaffleProcessor(
	consumer *queue.KafkaConsumer,
	redis *redis.Client,
	producer *queue.KafkaProducer,
	batchSize int,
) *RaffleProcessor {
	return &RaffleProcessor{
		kafkaConsumer: consumer,
		redisClient:   redis,
		kafkaProducer: producer,
		batchSize:     batchSize,
	}
}

// RunRaffle executes the raffle drawing (runs every 30 seconds)
func (rp *RaffleProcessor) RunRaffle(
	ctx context.Context,
	flashSaleID int,
	maxWinners int,
	salt string,
) error {
	log.Printf("🎰 Starting raffle for flash sale %d", flashSaleID)

	// Step 1: Collect all entries from Kafka
	entries, err := rp.collectEntries(ctx)
	if err != nil {
		return err
	}

	log.Printf("📊 Collected %d entries", len(entries))

	if len(entries) == 0 {
		log.Println("⚠️ No entries in queue")
		return nil
	}

	// Step 2: Create contenders with scores
	contenders := rp.scoreContenders(entries, salt)

	// Step 3: Sort by score
	sort.Slice(contenders, func(i, j int) bool {
		return contenders[i].Score < contenders[j].Score
	})

	// Step 4: Select winners (hardcoded limit - no overselling!)
	winners := contenders[:min(maxWinners, len(contenders))]
	losers := contenders[len(winners):]

	log.Printf("🎉 Selected %d winners (limit: %d)", len(winners), maxWinners)
	log.Printf("😢 %d losers", len(losers))

	// Step 5: Store winners in Redis bitmap
	err = rp.storeWinners(ctx, flashSaleID, winners)
	if err != nil {
		return err
	}

	// Step 6: Notify winners
	err = rp.notifyWinners(ctx, flashSaleID, winners)
	if err != nil {
		return err
	}

	// Step 7: Notify losers (async, batch)
	go func() {
		if err := rp.notifyLosers(context.Background(), flashSaleID, losers); err != nil {
			log.Printf("❌ Error notifying losers: %v", err)
		}
	}()

	log.Printf("✅ Raffle completed successfully")
	return nil
}

// collectEntries reads all entries from Kafka (last 30 seconds)
func (rp *RaffleProcessor) collectEntries(ctx context.Context) ([]QueueEntry, error) {
	var entries []QueueEntry

	// Simulate reading from Kafka (in real: read message log for last 30s)
	// For now: return empty to show structure
	log.Println("📨 Reading entries from Kafka...")

	return entries, nil
}

// scoreContenders calculates score for each user
func (rp *RaffleProcessor) scoreContenders(entries []QueueEntry, salt string) []Contender {
	contenders := make([]Contender, 0, len(entries))

	for _, entry := range entries {
		// Calculate SHA256 hash
		hashInput := append(
			binary.BigEndian.AppendUint64(nil, entry.UserID),
			[]byte(salt)...,
		)
		hash := sha256.Sum256(hashInput)

		// Convert first 8 bytes to uint64 score
		score := binary.BigEndian.Uint64(hash[:8])

		contenders = append(contenders, Contender{
			UserID: entry.UserID,
			Score:  score,
		})
	}

	log.Printf("📈 Scored %d contenders", len(contenders))
	return contenders
}

// storeWinners stores winners in Redis bitmap for fast lookup
func (rp *RaffleProcessor) storeWinners(
	ctx context.Context,
	flashSaleID int,
	winners []Contender,
) error {
	key := getWinnersBitmapKey(flashSaleID)

	log.Printf("💾 Storing %d winners in Redis...", len(winners))

	// Store each winner in bitmap
	for i, winner := range winners {
		// SetBit is atomic in Redis
		err := rp.redisClient.SetBit(ctx, key, int64(winner.UserID), 1).Err()
		if err != nil {
			return err
		}

		// Log progress every 100k
		if (i + 1)%100000 == 0 {
			log.Printf("  ✅ Stored %d/%d winners", i+1, len(winners))
		}
	}

	// Set expiry (24 hours)
	rp.redisClient.Expire(ctx, key, 24*time.Hour)

	log.Printf("✅ All %d winners stored", len(winners))
	return nil
}

// notifyWinners sends notifications to winners (priority)
func (rp *RaffleProcessor) notifyWinners(
	ctx context.Context,
	flashSaleID int,
	winners []Contender,
) error {
	log.Printf("📱 Notifying %d winners...", len(winners))

	type NotificationMsg struct {
		Type        string `json:"type"`
		UserID      uint64 `json:"user_id"`
		FlashSaleID int    `json:"flash_sale_id"`
		Message     string `json:"message"`
		Timestamp   int64  `json:"timestamp"`
	}

	for i, winner := range winners {
		msg := NotificationMsg{
			Type:        "WINNER",
			UserID:      winner.UserID,
			FlashSaleID: flashSaleID,
			Message:     "🎉 Congratulations! You won! Click here to pay within 10 minutes",
			Timestamp:   time.Now().Unix(),
		}

		msgBytes, _ := json.Marshal(msg)

		// Send to Kafka notification topic (high priority)
		// In real: use different partition for winners
		err := rp.kafkaProducer.SendMessage(ctx, msg)
		if err != nil {
			log.Printf("❌ Failed to notify winner %d: %v", winner.UserID, err)
		}

		if (i + 1)%100000 == 0 {
			log.Printf("  ✅ Notified %d/%d winners", i+1, len(winners))
		}
	}

	log.Printf("✅ All %d winners notified", len(winners))
	return nil
}

// notifyLosers sends notifications to losers (batch, deferred)
func (rp *RaffleProcessor) notifyLosers(
	ctx context.Context,
	flashSaleID int,
	losers []Contender,
) error {
	log.Printf("📧 Notifying %d losers (async)...", len(losers))

	type NotificationMsg struct {
		Type        string `json:"type"`
		UserID      uint64 `json:"user_id"`
		FlashSaleID int    `json:"flash_sale_id"`
		Message     string `json:"message"`
		Timestamp   int64  `json:"timestamp"`
	}

	batch := make([]NotificationMsg, 0, 1000)

	for i, loser := range losers {
		msg := NotificationMsg{
			Type:        "LOSER",
			UserID:      loser.UserID,
			FlashSaleID: flashSaleID,
			Message:     "Thank you for trying! Better luck next time.",
			Timestamp:   time.Now().Unix(),
		}

		batch = append(batch, msg)

		// Send in batches of 1000
		if len(batch) >= 1000 || i == len(losers)-1 {
			for _, m := range batch {
				rp.kafkaProducer.SendMessage(ctx, m)
			}
			batch = batch[:0]

			if (i + 1)%1000000 == 0 {
				log.Printf("  ✅ Queued %d/%d losers for notification", i+1, len(losers))
			}
		}
	}

	log.Printf("✅ All %d losers queued for notification", len(losers))
	return nil
}

// IsWinner checks if a user won the raffle
func (rp *RaffleProcessor) IsWinner(ctx context.Context, flashSaleID int, userID uint64) (bool, error) {
	key := getWinnersBitmapKey(flashSaleID)

	val, err := rp.redisClient.GetBit(ctx, key, int64(userID)).Result()
	if err != nil {
		return false, err
	}

	return val == 1, nil
}

// GetWinnerCount returns total number of winners
func (rp *RaffleProcessor) GetWinnerCount(ctx context.Context, flashSaleID int) (int64, error) {
	key := getWinnersBitmapKey(flashSaleID)

	count, err := rp.redisClient.BitCount(ctx, key, nil).Result()
	if err != nil {
		return 0, err
	}

	return count, nil
}

// Helper functions
func getWinnersBitmapKey(flashSaleID int) string {
	return "winners:" + string(rune(flashSaleID))
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
