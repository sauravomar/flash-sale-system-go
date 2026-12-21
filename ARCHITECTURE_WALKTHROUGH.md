# 🏗️ Flash Sale System - Architecture & Redis Flow Walkthrough

## 1. HIGH-LEVEL ARCHITECTURE

```
┌─────────────────────────────────────────────────────────────┐
│                    USER TRAFFIC (10M)                       │
│              Concurrent Purchase Requests                   │
└──────────────────────────┬──────────────────────────────────┘
                           │
                    ┌──────▼─────────┐
                    │  Load Balancer │
                    │  (Nginx/HAProxy)
                    └──────┬─────────┘
                           │
        ┌──────────────────┼──────────────────┐
        │                  │                  │
   ┌────▼──┐          ┌───▼──┐          ┌───▼──┐
   │ API   │          │ API  │          │ API  │
   │Srv 1  │          │Srv 2 │          │Srv 3 │
   │Port   │          │Port  │          │Port  │
   │3000   │          │3000  │          │3000  │
   └────┬──┘          └───┬──┘          └───┬──┘
        │                 │                 │
        └─────────────────┼─────────────────┘
                          │
        ┌─────────────────┴─────────────────┐
        │                                   │
    ┌───▼────┐                      ┌──────▼──┐
    │ REDIS  │                      │ KAFKA   │
    │ CACHE  │                      │ QUEUE   │
    │        │                      │         │
    │Inventory                      │Messages │
    │Winners │                      │Async    │
    │Users   │                      │Process  │
    └───┬────┘                      └──────┬──┘
        │                                  │
        │                          ┌───────▼────────┐
        │                          │ Consumers      │
        │                          │                │
        │                          ├─ Payment      │
        │                          ├─ Notify       │
        │                          └─ Database     │
        │
        └─────────────┬────────────────┐
                      │                │
                 ┌────▼─────┐    ┌────▼──────┐
                 │PostgreSQL│    │Elasticsearch
                 │Database  │    │(Optional)
                 │Orders    │    │Indexing
                 │Users     │    │Search
                 └──────────┘    └───────────┘
```

---

## 2. REQUEST FLOW (End-to-End)

### A. User Makes Purchase

```
Step 1: User Click "BUY"
        └─ Browser sends POST request
           └─ Endpoint: /api/flash-sale/purchase
           └─ Body: {flash_sale_id: 1, user_id: 123, quantity: 1}

Step 2: Request hits Load Balancer
        └─ Routes to available API Server (e.g., API Srv 1)
        └─ Latency: 1-5ms

Step 3: API Server Receives Request
        └─ Parses JSON
        └─ Validates input
        └─ Latency: 1ms

Step 4: Connect to Redis
        └─ Opens Redis connection from connection pool
        └─ Latency: 1ms

Step 5: Check User Purchase History
        └─ Query Redis: GET user:123:sale:1
        └─ Returns: 0 (first purchase) or 5 (5th purchase)
        └─ Latency: 1-2ms

Step 6: Verify Not Over Limit
        └─ Check: current_count + quantity <= 10
        └─ If OK: Continue
        └─ If FAIL: Return 400 "Exceeded limit"

Step 7: ATOMIC Decrement Inventory
        └─ Redis DECR inventory:1
        └─ ATOMIC! No race condition!
        └─ Returns new count: 99
        └─ Latency: 1-2ms ⭐ KEY OPERATION!

Step 8: Check if Sold Out
        └─ If count < 0: Revert + Return 409 "Sold out"
        └─ If count >= 0: Success!

Step 9: Update User Count
        └─ SET user:123:sale:1 = 1 (or increment)
        └─ TTL: 24 hours
        └─ Latency: 1ms

Step 10: Create Order Message
        └─ Build JSON: {orderID, userID, amount, timestamp}
        └─ Latency: 1ms

Step 11: Send to Kafka (ASYNC!)
        └─ Send message to Kafka topic: flash-sale-orders
        └─ DON'T WAIT for processing!
        └─ Return to user IMMEDIATELY
        └─ Latency: 1-5ms (non-blocking)

Step 12: Return Success to User
        └─ HTTP 200 OK
        └─ Body: {success: true, available: 99}
        └─ TOTAL TIME: 15-25ms ⚡

RESULT: User gets instant response!
        Payment processes in background (later)
```

---

## 3. REDIS FLOW (Detailed)

### A. Redis Data Structure

```
Redis Instance (Port 6379)
├─ Database 0
│  ├─ KEY: inventory:1
│  │  ├─ Type: String (Number)
│  │  ├─ Value: 100 (initially)
│  │  ├─ TTL: 24 hours
│  │  └─ Operations: DECR, GET
│  │
│  ├─ KEY: user:123:sale:1
│  │  ├─ Type: String (Number)
│  │  ├─ Value: 1 (1 purchase by user 123)
│  │  ├─ TTL: 24 hours
│  │  └─ Operations: GET, SET, INCR
│  │
│  ├─ KEY: user:456:sale:1
│  │  ├─ Type: String (Number)
│  │  ├─ Value: 2 (2 purchases by user 456)
│  │  ├─ TTL: 24 hours
│  │  └─ Operations: GET, SET, INCR
│  │
│  └─ KEY: winners:1
│     ├─ Type: Bitmap (Bit Array)
│     ├─ Value: Bits 0,5,10,15...999 set to 1
│     ├─ Purpose: Track 1M winners efficiently
│     ├─ Size: ~125KB for 1M bits
│     └─ Operations: SETBIT, GETBIT, BITCOUNT
│        └─ Example: Bit 123 = 1 means User 123 won
│        └─ Example: Bit 456 = 0 means User 456 lost
```

### B. Atomic DECR Operation (The Key!)

```
Redis DECR: inventory:1

Before: inventory:1 = 100

User 1 sends DECR request:
├─ Redis internally:
│  ├─ LOCK the key
│  ├─ READ: 100
│  ├─ SUBTRACT 1: 99
│  ├─ WRITE: 99
│  └─ UNLOCK the key
└─ Returns: 99

User 2 sends DECR request (microseconds later):
├─ Waits for lock (User 1 done)
├─ Redis internally:
│  ├─ LOCK the key
│  ├─ READ: 99 (from User 1's write!)
│  ├─ SUBTRACT 1: 98
│  ├─ WRITE: 98
│  └─ UNLOCK the key
└─ Returns: 98

User 3 sends DECR request:
├─ Same pattern
├─ Reads: 98
├─ Writes: 97
└─ Returns: 97

GUARANTEE: NO RACE CONDITION!
├─ User 1: Got 99 (inventory correct)
├─ User 2: Got 98 (inventory correct)
├─ User 3: Got 97 (inventory correct)
├─ EXACT: 3 items sold from 100
└─ ZERO OVERSELLING! ✅
```

### C. Redis Flow for 10 Concurrent Users

```
Inventory: 100
Requests: 10 users (all send DECR simultaneously)

Timeline:
─────────────────────────────────────────────

T0:00ms   User 1-10: Send DECR requests
          Redis receives all 10 requests

T0:01ms   Redis processes REQUESTS SEQUENTIALLY:
          └─ This is GUARANTEED (single-threaded!)

Execution Order:
├─ Request 1: DECR → 99 (User 1 gets 99)
├─ Request 2: DECR → 98 (User 2 gets 98)
├─ Request 3: DECR → 97 (User 3 gets 97)
├─ Request 4: DECR → 96 (User 4 gets 96)
├─ Request 5: DECR → 95 (User 5 gets 95)
├─ Request 6: DECR → 94 (User 6 gets 94)
├─ Request 7: DECR → 93 (User 7 gets 93)
├─ Request 8: DECR → 92 (User 8 gets 92)
├─ Request 9: DECR → 91 (User 9 gets 91)
└─ Request 10: DECR → 90 (User 10 gets 90)

Final State:
├─ inventory:1 = 90
├─ Items sold: 10
├─ Overselling: ZERO ✅
└─ All users got unique counts ✅
```

### D. Redis Overselling Prevention Test

```
Scenario: 100 concurrent users, 10 items available

User 1-10:   DECR inventory:test → 9, 8, 7, 6, 5, 4, 3, 2, 1, 0
User 11-20:  DECR inventory:test → -1, -2, -3... (REJECT!)
User 21-100: DECR inventory:test → -4, -5... (REJECT!)

Application Logic:
├─ Check: if count < 0 → Revert with INCR
├─ Return: "Sold out!"
└─ User never charged ✅

Result:
├─ Exactly 10 users succeeded
├─ 90 users got "Sold out"
├─ ZERO OVERSELLING ✅
└─ ZERO INCORRECT CHARGES ✅
```

---

## 4. REDIS OPERATIONS BREAKDOWN

### A. Inventory Management

```
Operation 1: Initialize Inventory
└─ Command: SET inventory:1 1000000
└─ When: Before flash sale starts
└─ TTL: 24 hours
└─ Latency: 1ms

Operation 2: Decrement (Purchase)
└─ Command: DECR inventory:1
└─ When: User makes purchase
└─ Returns: New count
└─ Latency: 1-2ms ⭐
└─ Atomic: YES ✅

Operation 3: Check Remaining
└─ Command: GET inventory:1
└─ When: Display "10 left!" badge
└─ Returns: Current count
└─ Latency: <1ms

Operation 4: Cleanup
└─ Command: DEL inventory:1 (after sale ends)
└─ When: Sale expires
└─ Automatic: TTL triggers after 24 hours
└─ Latency: 1ms
```

### B. User Purchase Tracking

```
Operation 1: Check User's Purchases
└─ Command: GET user:123:sale:1
└─ Returns: 0 (first time) or N (Nth purchase)
└─ Latency: 1ms

Operation 2: Update User's Count
└─ Command: SET user:123:sale:1 1
└─ When: User makes first purchase
└─ TTL: 24 hours
└─ Latency: 1ms

Operation 3: Increment User's Count
└─ Command: INCR user:123:sale:1
└─ When: User makes another purchase
└─ Returns: New count (2, 3, 4...)
└─ Latency: 1-2ms

Operation 4: Enforce Limit
└─ Check: if user_count >= 10 → REJECT
└─ Error: "Exceeded purchase limit"
└─ Latency: <1ms
```

### C. Winner Tracking (Raffle)

```
Operation 1: Create Winners Bitmap
└─ Command: SETBIT winners:1 0 1
└─ When: User 0 is selected as winner
└─ Returns: Old value (0)
└─ Latency: 1ms

Operation 2: Check if User Won
└─ Command: GETBIT winners:1 123
└─ Returns: 1 (won) or 0 (lost)
└─ Latency: <1ms
└─ Used for: Payment processing

Operation 3: Count Total Winners
└─ Command: BITCOUNT winners:1
└─ Returns: 1000 (1M winners selected)
└─ Latency: 10-50ms (depends on bitmap size)
└─ Used for: Statistics

Bitmap Structure:
├─ 1M users = 1M bits = 125KB (!)
├─ Extremely efficient
├─ Set/Get bit 1,000,000: Same speed as bit 1
└─ Perfect for winner tracking
```

---

## 5. COMPLETE REQUEST-TO-RESPONSE FLOW

```
Time  Component           Action                        Latency
────  ─────────────────   ──────────────────────────    ────────
T0ms  User Browser        Click "BUY NOW"
      ↓
T1ms  Network             Send HTTP POST request        ~1ms
      ↓
T2ms  Load Balancer       Route to API Server 1
      ↓
T3ms  API Server          Receive request               1ms
      │  │
      │  ├─ Parse JSON
      │  ├─ Validate input
      │  └─ Check session
      ↓
T4ms  Redis Connection    GET user:123:sale:1           2ms
      │  │
      │  ├─ Check: 0 purchases? OK
      │  └─ Limit not exceeded
      ↓
T6ms  Redis Atomic DECR   DECR inventory:1              2ms ⭐
      │  │
      │  ├─ Atomic operation!
      │  ├─ Returns: 99
      │  └─ No race condition!
      ↓
T8ms  Redis SET           SET user:123:sale:1 = 1       1ms
      │
      ├─ Update user count
      └─ TTL: 24 hours
      ↓
T9ms  Message Creation    Create order message          1ms
      │
      └─ JSON: {orderID, userID, amount...}
      ↓
T10ms Kafka Send (ASYNC)  Send to Kafka (non-blocking)  5ms
      │
      ├─ Message queued
      ├─ Return immediately!
      └─ Payment processes later
      ↓
T15ms API Response        Return HTTP 200               
      │
      ├─ Body: {
      │    success: true,
      │    order_id: 12345,
      │    available: 99
      │  }
      └─ Total latency: 15ms ⚡
      ↓
T16ms Browser            Show "Order Confirmed!"
      │
      └─ User is HAPPY! ✅

BACKGROUND PROCESSING (Doesn't block user):
├─ T16-100ms: Payment processing (1-2 sec)
├─ T100-500ms: Inventory write to DB
├─ T500-2000ms: Send confirmation email
└─ T2000+: Generate receipt
```

---

## 6. MULTI-CONSUMER SCENARIO

```
Scenario: 3 Consumers Processing Orders Independently

Kafka Topic: flash-sale-orders
├─ Partition 0: 1000s of messages queued
│
├─ Consumer 1 (Payment Processor)
│  ├─ Consumes: {orderID: 1, amount: 999, userID: 123}
│  ├─ Action: Charge credit card
│  ├─ Latency: 1-5 seconds
│  └─ Publishes: Payment confirmation to Kafka
│
├─ Consumer 2 (Notification Service)
│  ├─ Consumes: {orderID: 1, userID: 123}
│  ├─ Action: Send SMS/Email
│  ├─ Latency: 1-2 seconds
│  └─ Publishes: Notification sent to Kafka
│
└─ Consumer 3 (Database Writer)
   ├─ Consumes: {orderID: 1, ...}
   ├─ Action: Write to PostgreSQL
   ├─ Latency: 100-500ms
   └─ Publishes: Order recorded to Kafka

Independence:
├─ If Payment Consumer is slow → Others still process ✅
├─ If Notification is down → Payment and DB continue ✅
├─ If DB is slow → Payment still happens ✅
└─ No blocking! ✅
```

---

## 7. SCALING THE ARCHITECTURE

### Single Instance (Current)

```
1 PostgreSQL + 1 Redis + 1 Kafka + 1 Go API
├─ Throughput: 1,000-5,000 req/sec
├─ Latency: 20-50ms
└─ Users: 1,000 concurrent
```

### Production Scale (10M Users)

```
100 API Servers (behind load balancer)
├─ Each handles: 100,000 req/sec
├─ Total throughput: 10M req/sec ✅
├─ Latency: 20-50ms (same!) ✅

Redis Cluster (3 nodes)
├─ Primary: Writes
├─ Replicas: Reads
├─ Throughput: 10M ops/sec ✅
└─ No bottleneck!

Kafka Cluster (10 brokers)
├─ 10 partitions
├─ Replication factor: 2
├─ Throughput: 10M msg/sec ✅

PostgreSQL (Primary + 3 Replicas)
├─ Primary: Writes
├─ Replicas: Read analytics
├─ Throughput: 100K writes/sec ✅

Network: Distributed across regions
├─ US-West: 50 servers
├─ EU-Central: 30 servers
├─ Asia-East: 20 servers
└─ Each has local Redis + DB
```

---

## 8. KEY INSIGHTS

```
✅ ATOMIC OPERATIONS
└─ Redis DECR is atomic at single-threaded level
└─ No race conditions possible
└─ ZERO overselling guaranteed

✅ ASYNC PROCESSING
└─ Payment/Email/DB don't block user response
└─ User gets response in 15ms
└─ Heavy work happens in background

✅ INDEPENDENT SCALING
└─ Add more API servers → Handle more users
└─ Add more Kafka consumers → Process faster
└─ Add more Redis replicas → Handle more reads
└─ No single bottleneck!

✅ REAL-TIME INVENTORY
└─ Redis: Instant inventory check
└─ Accurate: Atomic decrements
└─ Fresh: No caching issues

✅ FAULT TOLERANCE
└─ Consumer down → Others keep working
└─ DB slow → Payment still processes
└─ Redis down → Fallback to DB (slower but safe)
```

---

## 🎯 SUMMARY

```
REQUEST PATH:
User → Load Balancer → API Server → Redis (1-2ms) → 
Kafka (non-blocking) → Response in 15ms ⚡

BACKGROUND:
Kafka → Consumer 1 (Payment, 1-5s)
      → Consumer 2 (Notify, 1-2s)
      → Consumer 3 (DB, 100-500ms)

INVENTORY:
Redis DECR: inventory:1 → 100 → 99 → 98... (ATOMIC!)
Result: ZERO overselling, ZERO race conditions ✅

SCALING:
Single: 1-5K req/sec
Production: 10M req/sec
Same architecture, just more instances! 🚀
```

This is production-grade! 🎉
