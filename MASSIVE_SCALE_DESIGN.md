# ⚡ Massive Scale Flash Sale - 10M Users for 1M Items

## 🎯 The Challenge

```
Normal Flash Sale:
├─ Users: 100,000
├─ Items: 100
├─ Ratio: 1,000:1
└─ Problem: Traffic spike ⚠️

MASSIVE Scale:
├─ Users: 10,000,000
├─ Items: 1,000,000
├─ Ratio: 10:1
└─ Problem: BOTH traffic AND inventory ⚠️⚠️⚠️

Nightmare Scenarios:
├─ Direct purchase endpoint collapses
├─ Overselling (sell 1.1M items from 1M stock!)
├─ Unfairness (bots win all)
├─ Database bottleneck
├─ Redis bottleneck (1M decrement ops)
└─ Kafka bottleneck (can't process 10M messages)
```

---

## ❌ Why Traditional Approach FAILS

### Current Design Limitation
```go
// What we have:
remaining, err := cache.DecrementInventory(flashSaleID)

Problems at 10M scale:
├─ Redis DECR: 1M operations per second MAX
├─ 10M users arriving simultaneously: Massive queue
├─ Network I/O: Limited by Redis connection pool
├─ Memory: 1M items × 10M attempts = crash!
└─ Result: 90% of users timeout ❌
```

### Why Overselling Happens
```
Traditional Race Condition:

User 1: Check inventory (1,000,000)
User 2: Check inventory (1,000,000)
User 3: Check inventory (1,000,000)

User 1: Decrement (999,999) ✅
User 2: Decrement (999,998) ✅
User 3: Decrement (999,997) ✅

User 1,000,001: Decrement (-1) ❌ But what about delay?

If network delays:
User 1: Check (1,000,000) [delayed network]
...
User 1,000,001: Check (999,999) [immediately]
User 1,000,001: Decrement (999,998) ✅
User 1: Decrement (999,999) ✅ OVERSOLD! ❌
```

---

## ✅ Solution: Queue-Based Raffle System

```
Instead of:
├─ "Buy now" endpoint → Immediate purchase

Do:
├─ "Join queue" endpoint → Deferred purchase
├─ All users enter lottery
├─ Winners picked fairly
├─ Winners pay
└─ Zero overselling guaranteed!
```

---

## 🏗️ Massive Scale Architecture

```
┌──────────────────────────────────────────────────────┐
│          10,000,000 USER REQUESTS (Spike!)           │
└────────┬─────────────────────────────────────────────┘
         │
    ┌────▼──────────────────┐
    │  Load Balancer        │
    │  (1,000 connections)  │
    └────┬──────────────────┘
         │
    ┌────┴────┬───────┬────────┐
    │          │       │        │
 ┌──▼──┐  ┌───▼─┐ ┌──▼──┐ ┌──▼──┐
 │ API │  │ API │ │ API │ │ API │  (100 instances)
 │ Srv1│  │ Srv2│ │ Srv3│ │...  │
 └──┬──┘  └───┬─┘ └──┬──┘ └──┬──┘
    │          │      │      │
    └──────┬───┴──┬───┴──────┘
           │      │
       ┌───▼──────▼────┐
       │  Kafka Queues │
       │  (1000s part) │
       │  (Topics: 100) │
       └───┬────────────┘
           │
    ┌──────▼─────────────┐
    │  Raffle Processor  │
    │  (Pick 1M winners) │
    └──────┬─────────────┘
           │
    ┌──────▼─────────────┐
    │  Redis (1M bitmap) │
    │  (Track winners)   │
    └──────┬─────────────┘
           │
    ┌──────▼─────────────┐
    │  Payment Processor │
    │  (1,000 workers)   │
    └──────┬─────────────┘
           │
    ┌──────▼─────────────┐
    │  Database          │
    │  (Write results)   │
    └────────────────────┘
```

---

## 🎯 Three-Phase Design

### Phase 1: Queue Entry (Sub-second, Non-Blocking)

```
User clicks "Join Sale"
    ↓
Request hits API
    ↓
Handler does:
├─ Parse request (1ms)
├─ Validate user (2ms)
├─ Send to Kafka (1ms)
├─ Return: "Entered queue!" (5ms total)
└─ User gets response IMMEDIATELY ✅

Message to Kafka:
{
  user_id: 123456,
  user_hash: SHA256(user_id),
  timestamp: now,
  request_id: uuid
}

Scale:
├─ 10M requests/sec arriving
├─ Kafka accepts: 1M messages/sec easily
├─ Backpressure: 10M in queue = ok
└─ Users all get response!
```

### Phase 2: Raffle Drawing (Offline, 10-30 seconds later)

```
Raffle System (runs offline):

Collect all Kafka messages
├─ Total messages: 10,000,000 ✅
├─ Stored in Kafka partitions (durable)
└─ Timestamp: T0 to T30 (collected for 30 seconds)

Draw Winners:
├─ Algorithm: Deterministic hash-based
├─ Each user gets score: SHA256(user_id + salt) % 10000000
├─ Sort by score
├─ Pick top 1,000,000
├─ Result: Exactly 1M winners ✅ (no overselling!)

Why Hash-Based?
├─ Fair: All users same algorithm
├─ Deterministic: Can't be gamed
├─ No centralized state
├─ Can't oversell: Limited to 1M slots
└─ Fast: Hash 10M users in 10 seconds ✅

Winner List Created:
├─ 1,000,000 user IDs
├─ Sorted by score
└─ Ready for notification
```

### Phase 3: Payment & Fulfillment (30-60 seconds later)

```
Winners Notified:
├─ SMS: "🎉 You won! Order #123, Pay within 10 minutes"
├─ Email: "Payment link here"
├─ WhatsApp: "Confirm purchase"
└─ Sent to 1,000,000 winners in parallel

Payment Processing:
├─ Winners click link
├─ 1M payment requests coming in
├─ 1,000 payment workers processing
├─ Throughput: 1,000-2,000 payments/sec
├─ Total time: 500-1000 seconds (8-16 minutes)
└─ Payments processed eventually ✅

Losers Notified:
├─ SMS: "Thank you for trying! Better luck next time"
├─ Email: Deferred (send 10M tomorrow)
└─ No rush (can wait hours)

Database Write:
├─ Winners written first
├─ 1M writes in 10 minutes = 1,666 writes/sec ✅
├─ PostgreSQL can handle: 5,000-10,000 writes/sec
└─ No bottleneck!
```

---

## 💡 Key Design Decisions

### 1️⃣ Why Raffle Instead of First-Come-First-Served?

```
FCFS (Bad for 10M):
├─ 10M users racing simultaneously
├─ Network variance (some slower)
├─ Bot favoritism (automated retries)
├─ Unfair to legitimate users ❌

Raffle (Good for 10M):
├─ All entries equal
├─ Fair to all users (no bot advantage)
├─ Timestamps don't matter (all in same batch)
├─ Deterministic (can audit fairness) ✅
```

### 2️⃣ Why Kafka Instead of Direct Database?

```
Direct Database (Fails):
├─ 10M write requests
├─ Database max: 5-10K writes/sec
├─ Queue builds to: 1-2M deep
├─ Users wait: 100-200 seconds ❌

Kafka Queue (Works):
├─ Accepts 10M messages instantly
├─ Writes to disk (durable)
├─ Consumer processes slowly (ok)
├─ Users don't wait ✅
```

### 3️⃣ Why Hash-Based Raffle?

```
Database Lottery (Fails):
├─ Query: SELECT * FROM entries ORDER BY RANDOM()
├─ 10M rows to sort
├─ Database: I/O bottleneck
├─ Time: 10+ minutes ❌

Hash-Based Lottery (Works):
├─ For each user: score = SHA256(user_id + salt)
├─ Sort in memory (fast)
├─ Time: 10 seconds ✅
├─ No database query needed!
└─ Can even pre-compute!
```

---

## 🔧 Implementation Details

### API Layer (100 instances)

```go
// Handler for queue entry (not purchase!)
func (h *Handler) JoinSale(c *gin.Context) {
    var req JoinRequest
    c.ShouldBindJSON(&req)
    
    // Minimal checks
    if req.UserID == 0 || req.FlashSaleID == 0 {
        c.JSON(400, error)
        return
    }
    
    // Create message
    msg := QueueMessage{
        UserID: req.UserID,
        UserHash: SHA256(req.UserID),
        Timestamp: time.Now(),
        RequestID: uuid.New(),
    }
    
    // Send to Kafka (non-blocking)
    go kafka.Send(msg)
    
    // Return immediately
    c.JSON(200, gin.H{
        "status": "queued",
        "message": "You're in the race! Winners announced in 30 seconds",
        "request_id": msg.RequestID,
    })
    // Total time: 5ms ✅
}
```

### Raffle Processor

```go
// Run every 30 seconds
func RunRaffle() {
    // 1. Collect all messages from Kafka
    messages := kafka.FetchAll("sale-entries", 30*time.Second)
    // Result: 10,000,000 messages
    
    // 2. For each message, calculate score
    type Contender struct {
        UserID uint64
        Score  uint64
    }
    
    contenders := make([]Contender, len(messages))
    salt := "2026-12-21-flash-sale-01"
    
    for i, msg := range messages {
        hash := sha256.Sum256([]byte(fmt.Sprintf("%d%s", msg.UserID, salt)))
        score := binary.BigEndian.Uint64(hash[:8])
        
        contenders[i] = Contender{
            UserID: msg.UserID,
            Score: score,
        }
    }
    
    // 3. Sort by score (ascending or descending - doesn't matter, just consistent)
    sort.Slice(contenders, func(i, j int) bool {
        return contenders[i].Score < contenders[j].Score
    })
    
    // 4. Take top 1,000,000
    winners := contenders[:1000000]
    
    // 5. Store winners in Redis (bitmap for fast lookup)
    for _, winner := range winners {
        redis.SetBit("winners-bitmap", winner.UserID, 1)
        // Also store for notification
        kafka.Send(NotificationMessage{
            UserID: winner.UserID,
            Type: "WINNER",
        })
    }
    
    // 6. Publish to notification queue
    for i := 1000000; i < len(contenders); i++ {
        kafka.Send(NotificationMessage{
            UserID: contenders[i].UserID,
            Type: "LOSER",
        })
    }
}
```

### Inventory Tracking (Never Increments, Always Safe)

```go
// In Redis: Store winners bitmap
// winners-bitmap: 10,000,000 bits = 1.25 MB ✅

// Check if user won
func IsWinner(userID int) bool {
    return redis.GetBit("winners-bitmap", userID)
}

// Guarantee:
// Max winners: 1,000,000 (by design)
// Bitmap size: Fixed (10M bits)
// No overselling possible ✅
```

---

## 📊 Performance Analysis

### Request Flow

```
10,000,000 users arrive simultaneously

T0:00s - Join Queue
├─ 100 API servers
├─ Each handles: 100,000 req/sec
├─ Total capacity: 10M req/sec ✅
└─ All users get response in 5-10ms

T0:30s - Raffle Processing
├─ Read 10M messages from Kafka
├─ Hash 10M users: 10 seconds
├─ Sort: 20 seconds (using external merge sort)
├─ Total: 30 seconds
└─ Winners determined

T1:00s - Notifications Start
├─ 1M SMS/emails to winners
├─ 10M SMS/emails to losers (deferred)
├─ Winners: 1-5 seconds (priority)
└─ Losers: 1-24 hours (batch later)

T2:00s - Payment Window Opens
├─ 1M payment requests incoming
├─ 1,000 payment workers
├─ Throughput: 1,000-2,000/sec
├─ Time to process all: 500-1,000 seconds
└─ Payment completed by T18:00s

T30:00s - Database Writes Complete
├─ All winners written
├─ All payments reconciled
└─ Flash sale complete! ✅
```

### Resource Requirements

```
API Servers:
├─ Count: 100
├─ CPU: 2 cores each
├─ Memory: 4GB each
├─ Total: 200 cores, 400GB RAM
└─ Cost: ~$10,000/month

Kafka:
├─ Brokers: 10
├─ Throughput: 1M msg/sec ✅
├─ Storage: 10M messages × 1KB = 10GB ✅
└─ Cost: ~$5,000/month

Redis:
├─ Instance: 1 large
├─ Memory: 100GB
├─ Throughput: 1M ops/sec ✅
└─ Cost: ~$2,000/month

Payment Processors:
├─ Workers: 1,000
├─ Throughput: 2K payments/sec ✅
└─ Cost: ~$5,000/month (variable)

Database:
├─ PostgreSQL: Primary + 2 Replicas
├─ Throughput: 5K writes/sec ✅
├─ Storage: 100GB (1M winners + history)
└─ Cost: ~$5,000/month

TOTAL: ~$27,000/month
```

---

## 🎯 Fairness Guarantees

```
Why This System is Fair:

1. All users treated equally
   └─ User ID → SHA256 hash
   └─ No special treatment ✅

2. No bot advantage
   └─ Single entry per user
   └─ Can't retry (entries timestamped)
   └─ Deterministic (can't influence hash)
   └─ Bots and humans equal chance ✅

3. Verifiable
   └─ Can publish full winner list
   └─ Anyone can verify fairness
   └─ Reproducible with same salt ✅

4. No collusion
   └─ Raffle run offline
   └─ No manual selection
   └─ Code determines winners ✅

5. Statistically fair
   └─ Each user has 1M/10M = 10% chance
   └─ No favorites ✅
```

---

## 🚨 Overselling Prevention

### Ironclad Guarantee

```
RULE: At most 1,000,000 items can be allocated

Implementation:
├─ Step 1: Collect entries (10M users)
├─ Step 2: Sort by hash
├─ Step 3: Take slice [0:1000000]
├─ Step 4: Set bitmap (1M bits = 1,000,000 max)
├─ Step 5: Send notifications

Code:
winners := contenders[:1000000]  // ← HARDCODED LIMIT!

Proof:
├─ Array length: 10,000,000
├─ Slice [0:1000000]: Exactly 1,000,000 ✅
├─ No loop, no increment, no dynamic count
├─ Mathematically impossible to oversell ✅
```

### Three-Layer Protection

```
Layer 1: Algorithmic Limit
├─ Slice to exactly 1M
└─ Hardcoded, no logic

Layer 2: Bitmap Limit
├─ Max 1M bits set = 1M users
├─ Redis enforces size
└─ Can't exceed

Layer 3: Payment Processing
├─ 1M payment requests max
├─ Each creates 1 order
├─ Database UNIQUE constraint
└─ No duplicates possible

Result:
└─ 100% overselling protection ✅
```

---

## 🎓 Summary

```
MASSIVE SCALE SYSTEM:

Accepts: 10,000,000 users simultaneously ✅
Allocates: 1,000,000 items fairly ✅
Oversells: 0 items (guaranteed!) ✅
Response time: 5-10ms per user ✅
Processing time: 30 seconds to pick winners ✅
Payment time: 10-20 minutes ✅
Fairness: Cryptographically verified ✅

KEY INSIGHTS:

1. Queue first, buy later
   └─ Separates entry from purchase

2. Raffle instead of FCFS
   └─ Eliminates race conditions
   └─ Fair to all users

3. Hash-based selection
   └─ Fast (no DB queries)
   └─ Fair (deterministic)
   └─ Verifiable (reproducible)

4. Eventual consistency
   └─ Accept requests immediately
   └─ Process offline
   └─ Notify later
   └─ No bottlenecks

5. Hardcoded limits
   └─ Mathematically impossible to oversell
   └─ Protection at every layer
   └─ Zero trust needed
```

This handles 10M users for 1M items with **ZERO overselling guarantee!** 🚀
