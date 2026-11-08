# Design: late-registration-recovery

## Context

Registrations are resolved per subtree when the block is processed
(`ProcessBlockSubtree`, step 6.4 `lookupRegistrations`). A `/watch` stored after
that point is never matched: no STUMP, no BLOCK_PROCESSED for that URL, and the
record keeps the URL until the post-mine TTL (or forever — see decision 6).
The existing escape is `/reprocess`, a whole-block re-run scoped to one URL.

Two facts make a cheaper path possible. The block path already touches every
registered txid's record after mining (`BatchUpdateTTL`, one batched TouchOp
per 5,000 keys) at the moment the subtree's leaves and internal nodes are in
memory. And `/watch`'s `Add` reads the record (CAS loop) before writing.

## Goals / Non-Goals

**Goals:**

- Serve a late registration with the same STUMP + BLOCK_PROCESSED pair it
  would have received in time, at a cost independent of block size.
- Zero additional round trips on the block path; zero on `/watch`.
- No change required in arcade: the pair to a single URL is the shape
  `/reprocess` already delivers.
- Close the race between the registration lookup and the mark write.

**Non-Goals:**

- Serving txids nobody registered before the block (there is no record to
  carry a mark). `/reprocess` remains for those.
- Serving beyond the post-mine TTL (the mark lives on the record).
- Replacing `/reprocess` for reorg recovery or the watchdog.

## Decisions

### 1. Inline single-tx STUMP on the record, not a reference to the group STUMP

The mark stores the txid's own BRC-0074 path (0.5-0.7 KB for a 32k- to
1M-leaf subtree) rather than a `StumpRef`. A ref would be smaller, but the
api-server runs as its own deployment without a blob store, STUMP blobs are
pruned at `subtree.stumpDahOffset` (6 blocks) while registrations live
`postMineTTLSec` (1800 s), and the group STUMP flags every registered txid in
the subtree — handing it to another URL would disclose other subscribers'
txids (`subtree_processor.go` "Privacy: never leak merkle paths covering
another arcade's watched txids"). Building the single-tx path costs one
`stump.Build` with a one-entry index map over the already-built tree: height
steps per registered txid.

### 2. Piggyback on the post-mine TTL write

`BatchMarkMined` replaces `BatchUpdateTTL` on the block path: the same
`BatchOperate` per chunk, with four `PutOp`s added to the `TouchOp`. SQL does a
prepared per-row `UPDATE` in one transaction (the marked set is the registered
txids, small). Both stay best-effort, like the TTL write they extend: a failed
mark means the record simply carries none.

### 3. Read the mark inside Add

`AddReturningMined` returns what the CAS loop's `Get` already fetched (four
extra bins on the same read). `Add` keeps its signature and delegates, so
every other caller and both backends are unchanged except for the new method.

### 4. STUMP inline on the callback topic; BypassDedup on both messages

`CallbackTopicMessage.StumpInline` carries the path; callback-delivery uses it
when non-empty and otherwise falls back to `StumpRef`. Both the STUMP and the
BLOCK_PROCESSED set `BypassDedup`, as `/reprocess` output does: the URL may
already hold this block's dedup keys from other txids, and the
`(block, subtree, URL, type)` key would otherwise swallow the late pair.
The BLOCK_PROCESSED carries `expectedSubtreeIndices = [subtreeIndex]` and no
block enrichment (the api-server has no block metadata); the consumer falls
back to a datahub exactly as for a producer that could not build it. STUMP and
BLOCK_PROCESSED partition on different keys, so ordering between them is not
guaranteed — the consumer already tolerates BLOCK_PROCESSED-before-STUMP via
the expected set.

### 5. One post-write re-read closes the race

A `/watch` that lands after the subtree's registration lookup and before the
mark write is in neither the callback groups nor the `/watch` recovery (its
`Add` saw no mark). After writing the marks the worker re-reads the marked
txids (a small BatchGet) and serves any URL the groups did not cover with the
same pair. A `/watch` that lands after the mark write is served by `/watch`
itself. The re-read is skipped on `/reprocess`, which is scoped to one URL.

### 6. Fix the TTL reset in Add

`Add`'s update path wrote `Expiration 0`, which Aerospike reads as "namespace
default-ttl"; the shipped `aerospike.conf` sets `default-ttl 0`, never expire.
A `/watch` after mining therefore made the record permanent. The update path
now uses `TTLDontUpdate`; record creation keeps the namespace default. The SQL
backend never touched `expires_at` on re-add and is unchanged.

### 7. One flag, default off

`block.lateRegistrationRecovery` gates stamping, re-read and serving together.
Half states are harmless (marks nobody reads, or a reader that finds no marks),
but one switch is simpler to operate. Default false: the producers emit
`stumpInline` and `txidSetHash`, which every callback-delivery replica must
understand first (an older one would POST a STUMP without proof bytes and key
dedup the old way), so the rollout order is callback-delivery, then enable the
flag on api-server and subtree-worker. The all-in-one binary upgrades
atomically and can enable it at once.

## Risks / Trade-offs

- Storage: 0.5-0.7 KB per registered txid for the post-mine TTL. At the
  2026-10-31 stress-test peak (6.3 M tx/hour network-wide), a tenant watching
  10 % of the network would hold ~45 MB of marks in the 30-minute window.
- Rollout order: api-server and callback-delivery together (an old delivery
  cannot resolve `StumpInline`-only messages).
- `/watch` is unauthenticated by default; the mark exposes only the registered
  txid's own merkle path, which is public chain data and was already obtainable
  by registering in time.

### 8. Dedup identity, retries and failure handling (review fixes)

Delivery-side dedup keyed STUMPs on (block, subtree, URL, type) and
BLOCK_PROCESSED on (block, URL, type). A late callback bypassed the check but
still recorded that key, so if it was delivered before the regular callback
to the same URL the regular one was dropped — and a re-driven work item that
picked up a new registrant lost it the same way. STUMP and BLOCK_PROCESSED
now carry `txidSetHash`, the order-independent hash of the registrant txids
they serve, and the delivery service appends it to the key: late callbacks
(set = one txid) and regular callbacks (set = every registrant at lookup)
never collide, identical retries still dedup, and a retry whose set grew is
delivered.

With retries safe, a failed post-mark re-read fails the work item instead of
being logged, and `/watch` answers 503 when the recovery pair cannot be
queued (arcade retries non-permanent failures; `Add` is idempotent).
`/reprocess` no longer writes marks: a one-URL re-emit must not overwrite a
live mark with a block that lost a reorg. On Postgres the mark is read under
`SELECT ... FOR UPDATE` so a worker's mark write cannot slip between the mark
read and the URL insert, and marks are written set-wise in chunks rather than
one row per round trip.

The mark write itself stays best-effort, like the TTL write it rides on:
failing the work item on a mark-write error would turn a store
misconfiguration (an Aerospike namespace without nsup-period, which rejects
TTL writes) into a DLQ for every subtree before any STUMP is published. A txid
left unmarked — including the tail of a partially written SQL chunk series —
is served by the subscriber's own recovery, exactly as before this change;
the failure is logged at ERROR.
