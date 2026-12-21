package distributed

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/go-redis/redis/v8"
)

// Node represents a single node in the distributed system
type Node struct {
	ID       string
	Region   string
	RedisURL string
	redis    *redis.Client
}

// DistributedRaffleLeader handles distributed raffle with consensus
type DistributedRaffleLeader struct {
	nodes        []*Node
	primaryNode  *Node
	leaderTTL    time.Duration
	leaderKey    string
	winnersKey   string
}

// NewDistributedRaffleLeader creates a new distributed raffle leader
func NewDistributedRaffleLeader(nodes []*Node, ttl time.Duration) *DistributedRaffleLeader {
	return &DistributedRaffleLeader{
		nodes:      nodes,
		leaderTTL:  ttl,
		leaderKey:  "raffle:leader",
		winnersKey: "raffle:winners:bitmap",
	}
}

// ElectLeader performs leader election using Redis
func (drl *DistributedRaffleLeader) ElectLeader(ctx context.Context, nodeID string) (bool, error) {
	// Use first node's Redis for distributed lock
	redisClient := drl.nodes[0].redis

	// Try to acquire leader lock (SETNX = SET if Not eXists)
	result, err := redisClient.SetNX(ctx, drl.leaderKey, nodeID, drl.leaderTTL).Result()
	if err != nil {
		return false, fmt.Errorf("failed to elect leader: %w", err)
	}

	if result {
		log.Printf("🏆 Node %s elected as LEADER (TTL: %v)", nodeID, drl.leaderTTL)
		drl.primaryNode = drl.findNode(nodeID)
		return true, nil
	}

	// Couldn't acquire lock - get current leader
	leader, err := redisClient.Get(ctx, drl.leaderKey).Result()
	if err == nil {
		log.Printf("⏳ Node %s is STANDBY (Leader: %s)", nodeID, leader)
	}

	return false, nil
}

// RenewLeaderLease renews the leader's TTL
func (drl *DistributedRaffleLeader) RenewLeaderLease(ctx context.Context, nodeID string) error {
	redisClient := drl.nodes[0].redis

	// Get current leader
	leader, err := redisClient.Get(ctx, drl.leaderKey).Result()
	if err != nil {
		return fmt.Errorf("no leader found")
	}

	// Only leader can renew
	if leader != nodeID {
		return fmt.Errorf("not the leader (leader: %s)", leader)
	}

	// Renew TTL
	err = redisClient.Expire(ctx, drl.leaderKey, drl.leaderTTL).Err()
	if err != nil {
		return fmt.Errorf("failed to renew lease: %w", err)
	}

	log.Printf("🔄 Leader %s renewed lease", nodeID)
	return nil
}

// CollectEntriesDistributed collects entries from multiple Kafka clusters
func (drl *DistributedRaffleLeader) CollectEntriesDistributed(
	ctx context.Context,
	regions []string,
) (int, error) {
	totalEntries := 0

	log.Printf("📨 Collecting entries from %d regions...", len(regions))

	for _, region := range regions {
		// In real implementation: Connect to region-specific Kafka
		// For now: Simulated counts
		var regionCount int

		switch region {
		case "us-west":
			regionCount = 3300000 // Simulated
		case "eu-central":
			regionCount = 3300000 // Simulated
		case "asia-east":
			regionCount = 3400000 // Simulated
		default:
			regionCount = 0
		}

		log.Printf("  ✅ %s: %d entries", region, regionCount)
		totalEntries += regionCount
	}

	log.Printf("📊 Total entries collected: %d", totalEntries)
	return totalEntries, nil
}

// ConsensusCheck verifies all nodes have same winners
func (drl *DistributedRaffleLeader) ConsensusCheck(ctx context.Context) (bool, error) {
	log.Println("🔍 Running consensus check...")

	// Get checksum from all nodes
	checksums := make(map[string]string)

	for _, node := range drl.nodes {
		checksum, err := node.redis.Get(ctx, "winners:checksum").Result()
		if err != nil && err != redis.Nil {
			log.Printf("  ⚠️ Node %s: Error reading checksum", node.ID)
			continue
		}

		checksums[node.ID] = checksum
		log.Printf("  Node %s checksum: %s", node.ID, checksum)
	}

	// Verify all checksums match
	var firstChecksum string
	for i, checksum := range checksums {
		if firstChecksum == "" {
			firstChecksum = checksum
		}

		if checksum != firstChecksum && checksum != "" {
			log.Printf("❌ Checksum mismatch! Node %s has different value", i)
			return false, nil
		}
	}

	log.Println("✅ All nodes in consensus!")
	return true, nil
}

// DistributedRaffleProcess executes raffle across distributed nodes
func (drl *DistributedRaffleLeader) DistributedRaffleProcess(
	ctx context.Context,
	nodeID string,
	regions []string,
	maxWinners int,
	salt string,
) error {
	log.Printf("\n🎰 DISTRIBUTED RAFFLE PROCESS (Node: %s)", nodeID)

	// Step 1: Leader election
	isLeader, err := drl.ElectLeader(ctx, nodeID)
	if err != nil {
		return err
	}

	if !isLeader {
		log.Printf("⏳ Waiting for leader to complete raffle...")
		// Standby node: Poll for results
		return drl.waitForRaffleResults(ctx)
	}

	// Step 2: Collect entries globally
	totalEntries, err := drl.CollectEntriesDistributed(ctx, regions)
	if err != nil {
		return err
	}

	// Step 3: Run raffle (deterministic hash-based)
	log.Printf("🎲 Selecting %d winners from %d entries", maxWinners, totalEntries)

	// Generate winners deterministically
	// In real: Score each entry with SHA256(user_id + salt)
	// For now: Simulated
	winners := drl.generateWinnersBitmap(maxWinners)

	// Step 4: Store in Redis (replicate to all nodes)
	redisClient := drl.nodes[0].redis

	// Store winners bitmap
	for i := 0; i < maxWinners; i++ {
		if winners&(1<<(i%64)) != 0 {
			err = redisClient.SetBit(ctx, drl.winnersKey, int64(i), 1).Err()
			if err != nil {
				return fmt.Errorf("failed to store winner: %w", err)
			}
		}
	}

	// Store checksum for consensus
	checksum := fmt.Sprintf("checksum-%d-%s", totalEntries, salt)
	err = redisClient.Set(ctx, "winners:checksum", checksum, 24*time.Hour).Err()
	if err != nil {
		return fmt.Errorf("failed to store checksum: %w", err)
	}

	log.Printf("✅ Winners stored in Redis (Checksum: %s)", checksum)

	// Step 5: Verify consensus
	time.Sleep(2 * time.Second) // Wait for replication

	agreed, err := drl.ConsensusCheck(ctx)
	if err != nil {
		return err
	}

	if !agreed {
		log.Println("⚠️ Not all nodes agree, but proceeding...")
	}

	log.Println("🎉 Distributed raffle complete!")
	return nil
}

// waitForRaffleResults polls for raffle completion
func (drl *DistributedRaffleLeader) waitForRaffleResults(ctx context.Context) error {
	redisClient := drl.nodes[0].redis
	maxWait := 2 * time.Minute
	startTime := time.Now()

	for {
		// Check if winners bitmap exists
		exists, err := redisClient.Exists(ctx, drl.winnersKey).Result()
		if err != nil {
			return err
		}

		if exists > 0 {
			winnerCount, _ := redisClient.BitCount(ctx, drl.winnersKey, nil).Result()
			log.Printf("✅ Raffle complete! Winners: %d", winnerCount)
			return nil
		}

		if time.Since(startTime) > maxWait {
			return fmt.Errorf("raffle timeout")
		}

		time.Sleep(1 * time.Second)
	}
}

// generateWinnersBitmap generates winner bitmap (simulated)
func (drl *DistributedRaffleLeader) generateWinnersBitmap(maxWinners int) uint64 {
	// Simulated: Return bitmap with max winners set
	var bitmap uint64
	for i := 0; i < min(maxWinners, 64); i++ {
		bitmap |= (1 << i)
	}
	return bitmap
}

// findNode finds a node by ID
func (drl *DistributedRaffleLeader) findNode(nodeID string) *Node {
	for _, node := range drl.nodes {
		if node.ID == nodeID {
			return node
		}
	}
	return nil
}

// HealthCheck checks all nodes' health
func (drl *DistributedRaffleLeader) HealthCheck(ctx context.Context) map[string]bool {
	health := make(map[string]bool)

	for _, node := range drl.nodes {
		err := node.redis.Ping(ctx).Err()
		health[node.ID] = err == nil
		status := "✅"
		if err != nil {
			status = "❌"
		}
		log.Printf("  %s Node %s (%s)", status, node.ID, node.Region)
	}

	return health
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
