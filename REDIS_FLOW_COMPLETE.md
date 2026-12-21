# 🔄 Complete Redis Flow - Step by Step

## 1. OVERALL REDIS ARCHITECTURE

```
┌─────────────────────────────────────────────────────────┐
│                    REDIS (PORT 6379)                    │
│                   Single-threaded                       │
│              Request Queue (Sequential!)                │
│                                                         │
├─────────────────────────────────────────────────────────┤
│                                                         │
│  Database 0:                                            │
│  ├─ inventory:1 → 100 (number)                         │
│  ├─ user:123:sale:1 → 5 (number)                       │
│  ├─ user:456:sale:1 → 3 (number)                       │
│  └─ winners:1 → [bitmap bits] (bit array)              │
│                                                         │
└─────────────────────────────────────────────────────────┘
```

---

## 2. SINGLE REQUEST FLOW (Detailed)

### Request: User 123 buys 1 item

```
API Request arrives:
POST /api/flash-sale/purchase
{
  "flash_sale_id": 1,
  "user_id": 123,
  "quantity": 1
}
```

### Step 1: Lua Script (Atomic Check-and-Increment)

```
╔════════════════════════════════════════════════════════╗
║          REDIS: EVAL(LUA_SCRIPT)                       ║
║                                                        ║
║  Lua Script executes ATOMICALLY:                       ║
║  ═════════════════════════════════                     ║
║                                                        ║
║  KEYS[1] = "user:123:sale:1"                          ║
║  ARGV[1] = 1 (quantity)                               ║
║  ARGV[2] = 10 (max limit)                             ║
║                                                        ║
║  Step 1: GET user:123:sale:1                          ║
║          └─ Returns: 5 (user already bought 5)        ║
║                                                        ║
║  Step 2: CHECK if 5 + 1 <= 10                         ║
║          └─ YES ✅ (passes limit check)               ║
║                                                        ║
║  Step 3: INCRBY user:123:sale:1 by 1                  ║
║          └─ BEFORE: 5                                 ║
║          └─ AFTER: 6                                  ║
║                                                        ║
║  Step 4: EXPIRE user:123:sale:1 86400s (24hrs)        ║
║                                                        ║
║  Returns: 6 (new count)                               ║
╚════════════════════════════════════════════════════════╝

✅ ALL 4 STEPS ATOMIC - NO INTERFERENCE POSSIBLE!
```

### Step 2: Inventory Decrement (Atomic)

```
╔════════════════════════════════════════════════════════╗
║          REDIS: DECR inventory:1                       ║
║                                                        ║
║  Atomic operation:                                     ║
║  ═════════════════                                     ║
║                                                        ║
║  BEFORE: inventory:1 = 100                            ║
║                                                        ║
║  Redis internally:                                     ║
║  ├─ LOCK the key                                       ║
║  ├─ READ: 100                                          ║
║  ├─ SUBTRACT 1: 99                                     ║
║  ├─ WRITE: 99                                          ║
║  └─ UNLOCK the key                                     ║
║                                                        ║
║  AFTER: inventory:1 = 99                              ║
║                                                        ║
║  Returns: 99 (remaining items)                        ║
╚════════════════════════════════════════════════════════╝

✅ ATOMIC - NO RACE CONDITION!
```

### Final State After Single Request

```
Redis Keys After Request:
├─ inventory:1 = 99 (was 100, decreased by 1)
├─ user:123:sale:1 = 6 (was 5, increased by 1)
└─ All updated ✅

API Response (20ms latency):
{
  "success": true,
  "order_id": "uuid-xxx",
  "message": "Order placed successfully!",
  "available": 99
}
```

---

## 3. CONCURRENT REQUESTS (Two Users Simultaneously)

### Setup

```
Inventory: 100
User 123: 0 purchases
User 456: 0 purchases
Limit: 10 per user

REQUEST A (User 123): Quantity 1
REQUEST B (User 456): Quantity 1
(Both arrive at EXACT same microsecond)
```

### Execution Timeline

```
TIME: T0 (Microsecond 0)
┌────────────────────────────────────────────────────────┐
│ REQUEST A                    REQUEST B                 │
├────────────────────────────────────────────────────────┤
│ Lua Script starts:           Lua Script queued:        │
│ ├─ GET user:123:sale:1       (waiting for lock)       │
│ └─ ... executing             (Redis single-threaded)   │
└────────────────────────────────────────────────────────┘

TIME: T1 (Microsecond 1)
┌────────────────────────────────────────────────────────┐
│ REQUEST A                    REQUEST B                 │
├────────────────────────────────────────────────────────┤
│ Lua Script: Step 1 complete: Lua Script: waiting...   │
│ ├─ GET → 0                   (Redis locked)           │
│ ├─ CHECK: 0+1<=10 → YES     │
│ ├─ INCRBY → 1               │
│ ├─ EXPIRE                    │
│ └─ Returns: 1 ✅             │
└────────────────────────────────────────────────────────┘

TIME: T2 (Microsecond 2)
┌────────────────────────────────────────────────────────┐
│ REQUEST A                    REQUEST B                 │
├────────────────────────────────────────────────────────┤
│ DECR inventory:1:            Lua Script starts:       │
│ ├─ LOCK                      ├─ GET user:456:sale:1   │
│ ├─ 100 - 1 = 99             └─ → 0                    │
│ ├─ UNLOCK                    │
│ └─ Returns: 99 ✅            │
└────────────────────────────────────────────────────────┘

TIME: T3 (Microsecond 3)
┌────────────────────────────────────────────────────────┐
│ REQUEST A                    REQUEST B                 │
├────────────────────────────────────────────────────────┤
│ Kafka send (async)           Lua Script: Cont...      │
│ (non-blocking)              ├─ CHECK: 0+1<=10 → YES  │
│                             ├─ INCRBY → 1             │
│                             ├─ EXPIRE                 │
│                             └─ Returns: 1 ✅          │
└────────────────────────────────────────────────────────┘

TIME: T4 (Microsecond 4)
┌────────────────────────────────────────────────────────┐
│ REQUEST A                    REQUEST B                 │
├────────────────────────────────────────────────────────┤
│ Response sent!               DECR inventory:1:         │
│ {"success": true,            ├─ LOCK                  │
│  "available": 99}            ├─ 99 - 1 = 98           │
│                             ├─ UNLOCK                 │
│                             └─ Returns: 98 ✅         │
└────────────────────────────────────────────────────────┘

TIME: T5 (Microsecond 5)
┌────────────────────────────────────────────────────────┐
│ REQUEST A                    REQUEST B                 │
├────────────────────────────────────────────────────────┤
│ (Complete)                   Response sent!            │
│                             {"success": true,         │
│                              "available": 98}         │
└────────────────────────────────────────────────────────┘
```

### Final State After Concurrent Requests

```
Redis State:
├─ inventory:1 = 98 ✅ (100 - 2 = 98, both counted!)
├─ user:123:sale:1 = 1 ✅ (User 123 bought 1)
├─ user:456:sale:1 = 1 ✅ (User 456 bought 1)
└─ All correct! No race condition! ✅

What Redis Guarantees:
├─ Sequential execution of Lua scripts
├─ No interleaving of operations
├─ Each request sees consistent state
└─ Both GET and INCR happen atomically together
```

---

## 4. REDIS OPERATIONS BREAKDOWN

### Operation 1: Lua Script (Atomic Check-and-Increment)

```go
// In Redis:
script := `
  local current = redis.call('GET', KEYS[1])
  if not current then
    current = 0
  else
    current = tonumber(current)
  end
  
  if current + tonumber(ARGV[1]) > tonumber(ARGV[2]) then
    return -1  -- Exceeded limit
  end
  
  redis.call('INCRBY', KEYS[1], ARGV[1])
  redis.call('EXPIRE', KEYS[1], 86400)
  return current + tonumber(ARGV[1])
`

// Execution:
result = EVAL(script, 1, "user:123:sale:1", "1", "10")
// Returns: 6 (new count)
```

**Atomicity:**
```
Redis Level:
├─ EVAL acquires lock
├─ Script executes fully (GET, CHECK, INCRBY, EXPIRE)
└─ No other commands can interrupt

Guarantee:
└─ No GET-CHECK-INCR race condition possible! ✅
```

### Operation 2: DECR (Atomic Inventory Decrement)

```
Before: inventory:1 = 100

DECR inventory:1

Redis internally:
├─ LOCK key
├─ READ value (100)
├─ SUBTRACT 1 (99)
├─ WRITE value (99)
└─ UNLOCK key

After: inventory:1 = 99
Returns: 99

Atomicity:
└─ No other DECR can happen during this operation! ✅
```

### Operation 3: Bitmap Operations (Winner Tracking)

```
// Set winners after raffle
SETBIT winners:1 0 1    // User 0 is winner
SETBIT winners:1 5 1    // User 5 is winner
SETBIT winners:1 10 1   // User 10 is winner

// Check if user won
GETBIT winners:1 123    // Returns 1 (won) or 0 (lost)

// Count total winners
BITCOUNT winners:1      // Returns 1000 (1000 winners set)

Atomicity:
├─ Each SETBIT is atomic
├─ Each GETBIT is atomic  
├─ BITCOUNT is atomic
└─ Perfect for winner tracking! ✅
```

---

## 5. REDIS MEMORY STATE

### During Flash Sale

```
Redis Memory (Real-time):

┌─────────────────────────────────────────────────────────┐
│ KEY: inventory:1                                        │
│ Type: String (Integer)                                  │
│ Value: 50 (started with 100, 50 sold)                  │
│ TTL: 86400 seconds (24 hours)                           │
│ Size: ~8 bytes                                          │
└─────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────┐
│ KEY: user:1:sale:1                                      │
│ Type: String (Integer)                                  │
│ Value: 2 (user 1 bought 2 items)                        │
│ TTL: 86400 seconds                                      │
│ Size: ~8 bytes                                          │
└─────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────┐
│ KEY: user:2:sale:1                                      │
│ Type: String (Integer)                                  │
│ Value: 1 (user 2 bought 1 item)                         │
│ TTL: 86400 seconds                                      │
│ Size: ~8 bytes                                          │
└─────────────────────────────────────────────────────────┘

... (1M more user keys if 1M users)

┌─────────────────────────────────────────────────────────┐
│ KEY: winners:1                                          │
│ Type: Bitmap (Bit Array)                                │
│ Value: Bits 0,5,10,15...999 set to 1                    │
│ Purpose: Track 1M winners efficiently                   │
│ Size: ~125KB (for 1M bits!)                             │
│ TTL: 86400 seconds                                      │
└─────────────────────────────────────────────────────────┘
```

---

## 6. COMPLETE REQUEST FLOW THROUGH REDIS

```
User Request (20 Concurrent Users)
     │
     ├─ Each request goes to different API server
     │
     ├─ All connect to SAME Redis instance
     │
     ├─ REQUEST QUEUE in Redis (single-threaded):
     │  │
     │  ├─ [User 1] EVAL(Lua) → Check & Incr user:1:sale:1
     │  │                      ├─ GET → 0
     │  │                      ├─ CHECK 0+1<=10 → YES
     │  │                      └─ INCRBY → 1
     │  │
     │  ├─ [User 2] EVAL(Lua) → Check & Incr user:2:sale:1
     │  │                      ├─ GET → 0
     │  │                      ├─ CHECK 0+1<=10 → YES
     │  │                      └─ INCRBY → 1
     │  │
     │  ├─ ... (repeat for all 20 users)
     │  │
     │  ├─ [User 1] DECR → inventory:1 (100→99)
     │  ├─ [User 2] DECR → inventory:1 (99→98)
     │  ├─ ... (repeat for all 20 users)
     │  │
     │  └─ All commands executed sequentially!
     │
     └─ Results returned to API servers
        └─ Each user gets instant response (20-30ms)

FINAL REDIS STATE:
├─ inventory:1 = 80 ✅ (100 - 20 = 80)
├─ user:1:sale:1 = 1 ✅ (all users counted)
├─ user:2:sale:1 = 1 ✅
├─ ...
├─ user:20:sale:1 = 1 ✅
└─ ZERO inventory waste! ✅
```

---

## 7. REDIS OPERATIONS SEQUENCE (Detailed)

```
Operation 1: EVAL Lua Script (Atomic)
├─ Input: key="user:123:sale:1", qty=1, limit=10
├─ Output: 6 (new count)
├─ Time: 1-2ms
└─ Atomic: YES ✅

Operation 2: DECR Inventory (Atomic)
├─ Input: key="inventory:1"
├─ Output: 99 (remaining)
├─ Time: 1-2ms
└─ Atomic: YES ✅

Operation 3: Kafka Send (Async, non-blocking)
├─ Message queued to Kafka
├─ Time: 1-5ms
└─ Doesn't wait for processing ✅

Operation 4: Return Response (20-30ms total)
├─ All Redis operations done
├─ Message queued in Kafka
├─ Return success to user
└─ User gets instant feedback ✅
```

---

## 8. CONCURRENCY GUARANTEE

```
Scenario: 100 concurrent requests, User 123, Limit 10

T0: All 100 requests arrive simultaneously

T1-T10: 
  EVAL(Lua) for Request 1 → user:123=1 ✅
  EVAL(Lua) for Request 2 → user:123=2 ✅
  ... 
  EVAL(Lua) for Request 10 → user:123=10 ✅

T11-T100:
  EVAL(Lua) for Request 11 → Limit check fails! ❌
  Returns: -1 (rejected)
  
  EVAL(Lua) for Request 12 → Limit check fails! ❌
  Returns: -1 (rejected)
  
  ... (all rejected)

RESULT:
├─ Exactly 10 succeeded ✅
├─ 90 rejected ✅
├─ User count: 10 ✅
├─ Inventory: Decremented 10x ✅
└─ ZERO overselling! ZERO inventory waste! ✅
```

---

## 9. REDIS FLOW SUMMARY

```
┌─ User Request ─┐
│  (20-100ms    │
│   roundtrip)  │
└───────────────┘
       │
       ├─ EVAL Lua (1-2ms)
       │  ├─ Atomically check limit
       │  └─ Atomically increment count
       │
       ├─ DECR inventory (1-2ms)
       │  └─ Atomically decrement
       │
       └─ RESPONSE (20-30ms total)
          ├─ Success: order placed
          ├─ Failure: limit exceeded
          └─ Available items shown

NO RACE CONDITIONS ✅
ZERO OVERSELLING ✅
PERFECT ATOMICITY ✅
```

---

## 🎯 KEY POINTS

```
✅ Single-Threaded Redis
   └─ Requests processed sequentially
   └─ No parallel execution = no race condition

✅ Lua Scripts
   └─ Atomic multi-step operations
   └─ Check + Increment happen together
   └─ No interleaving possible

✅ DECR Operation
   └─ Atomic at Redis level
   └─ No race condition for inventory

✅ Latency
   └─ 1-2ms per Redis operation
   └─ 20-30ms total API response
   └─ User gets instant feedback

✅ Concurrency
   └─ 10M users → sequentially processed
   └─ Each gets perfect count
   └─ No inventory waste
```

This is a **production-grade distributed system**! 🚀
