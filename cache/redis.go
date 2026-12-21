package cache

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/go-redis/redis/v8"
)

type RedisCache struct {
	client *redis.Client
}

// NewRedisCache creates a new Redis cache instance
func NewRedisCache(addr string) *RedisCache {
	client := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: "",
		DB:       0,
	})

	// Test connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := client.Ping(ctx).Err()
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}

	log.Println("✅ Connected to Redis")
	return &RedisCache{client: client}
}

// InitializeInventory sets up inventory for flash sale
func (rc *RedisCache) InitializeInventory(ctx context.Context, flashSaleID int, totalInventory int) error {
	key := fmt.Sprintf("inventory:%d", flashSaleID)

	// Set inventory
	err := rc.client.Set(ctx, key, totalInventory, 24*time.Hour).Err()
	if err != nil {
		return fmt.Errorf("failed to initialize inventory: %w", err)
	}

	log.Printf("✅ Initialized inventory for flash sale %d: %d units", flashSaleID, totalInventory)
	return nil
}

// DecrementInventory atomically decrements inventory
// Returns the remaining count, or error if would go negative
func (rc *RedisCache) DecrementInventory(ctx context.Context, flashSaleID int) (int, error) {
	key := fmt.Sprintf("inventory:%d", flashSaleID)

	// Decrement
	val, err := rc.client.Decr(ctx, key).Result()
	if err != nil {
		return 0, fmt.Errorf("failed to decrement inventory: %w", err)
	}

	// If negative, increment back (inventory was exhausted)
	if val < 0 {
		rc.client.Incr(ctx, key)
		return 0, fmt.Errorf("inventory exhausted")
	}

	return int(val), nil
}

// GetInventory gets current inventory count
func (rc *RedisCache) GetInventory(ctx context.Context, flashSaleID int) (int, error) {
	key := fmt.Sprintf("inventory:%d", flashSaleID)

	val, err := rc.client.Get(ctx, key).Result()
	if err != nil {
		return 0, fmt.Errorf("failed to get inventory: %w", err)
	}

	count, err := strconv.Atoi(val)
	if err != nil {
		return 0, fmt.Errorf("invalid inventory value: %w", err)
	}

	return count, nil
}

// IncrementUserPurchaseCount atomically increments user purchase count
func (rc *RedisCache) IncrementUserPurchaseCount(ctx context.Context, userID int, flashSaleID int, quantity int) error {
	key := fmt.Sprintf("user:%d:sale:%d", userID, flashSaleID)

	// Use background context for INCR to avoid timeout issues
	bgCtx := context.Background()

	for i := 0; i < quantity; i++ {
		_, err := rc.client.Incr(bgCtx, key).Result()
		if err != nil {
			return fmt.Errorf("failed to increment user purchase count: %w", err)
		}
	}

	rc.client.Expire(bgCtx, key, 24*time.Hour)

	return nil
}

// CheckAndIncrementUserCount atomically checks limit and increments user purchase count
// Returns current count after increment, or error if would exceed limit
func (rc *RedisCache) CheckAndIncrementUserCount(ctx context.Context, userID int, flashSaleID int, quantity int, maxLimit int) (int, error) {
	key := fmt.Sprintf("user:%d:sale:%d", userID, flashSaleID)

	// Lua script: atomic check-and-increment
	// KEYS[1] = user key
	// ARGV[1] = quantity to add
	// ARGV[2] = max limit
	// Returns: new count if OK, -1 if would exceed limit
	script := redis.NewScript(`
		local current = redis.call('GET', KEYS[1])
		if not current then
			current = 0
		else
			current = tonumber(current)
		end

		if current + tonumber(ARGV[1]) > tonumber(ARGV[2]) then
			return -1
		end

		redis.call('INCRBY', KEYS[1], ARGV[1])
		redis.call('EXPIRE', KEYS[1], 86400)
		return current + tonumber(ARGV[1])
	`)

	result, err := script.Run(ctx, rc.client, []string{key}, quantity, maxLimit).Result()
	if err != nil {
		return 0, fmt.Errorf("failed to check and increment: %w", err)
	}

	val := result.(int64)
	if val == -1 {
		return 0, fmt.Errorf("would exceed purchase limit")
	}

	return int(val), nil
}

// GetUserPurchaseCount gets how many this user has purchased
func (rc *RedisCache) GetUserPurchaseCount(ctx context.Context, userID int, flashSaleID int) (int, error) {
	key := fmt.Sprintf("user:%d:sale:%d", userID, flashSaleID)

	val, err := rc.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return 0, nil // User hasn't purchased yet
	}
	if err != nil {
		return 0, fmt.Errorf("failed to get user purchase count: %w", err)
	}

	count, err := strconv.Atoi(val)
	if err != nil {
		return 0, fmt.Errorf("invalid count value: %w", err)
	}

	return count, nil
}

// Close closes Redis connection
func (rc *RedisCache) Close() error {
	return rc.client.Close()
}
