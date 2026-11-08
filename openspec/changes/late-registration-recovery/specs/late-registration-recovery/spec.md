# late-registration-recovery Specification

## Purpose
Serve a /watch that arrives after its txid's block was processed, using the
mined mark left on the registration record, without reprocessing the block.
Traces to requirements.md "arcade receives callback with STUMP in block".

## ADDED Requirements

### Requirement: Serve late registrations from the mined mark
When `/watch` stores a registration on a record that carries a mined mark and
`block.lateRegistrationRecovery` is enabled, the api-server SHALL publish to
the registering URL only: a `STUMP` message with `blockHash`, `subtreeIndex`
and the mark's single-tx STUMP bytes inline (`stumpInline`), and a
`BLOCK_PROCESSED` message with `blockHash` and `expectedSubtreeIndices` equal
to `[subtreeIndex]`. Both SHALL set `bypassDedup` and carry `txidSetHash`.
The registration SHALL be stored before publishing. If the publish fails,
`/watch` SHALL answer 503 and count the failure — the registration stays
stored, so an idempotent retry re-runs the recovery; otherwise it SHALL
answer 200.

#### Scenario: Mined txid registered late
- **WHEN** /watch is called for a txid whose record has a mined mark
- **THEN** the response is 200 and the registering URL receives one STUMP
  containing exactly that txid as a txid leaf and one BLOCK_PROCESSED for the
  block, delivered even if the URL already received callbacks for that block

#### Scenario: Not yet mined
- **WHEN** /watch is called for a txid whose record has no mined mark
- **THEN** behavior is unchanged and nothing is published

#### Scenario: Recovery disabled or no producer
- **WHEN** `block.lateRegistrationRecovery` is false, or the api-server has no
  callback producer
- **THEN** /watch stores the registration and publishes nothing

#### Scenario: Publish failure
- **WHEN** the callback-topic publish fails
- **THEN** /watch answers 503 with the registration stored, so a retrying
  client re-submits and the recovery runs again; the failure is counted as
  `merkle_late_registration_total{outcome="publish_failed"}`

### Requirement: Recovery callbacks carry their own dedup identity
Late-registration STUMP and BLOCK_PROCESSED messages SHALL carry `txidSetHash`
(the registrant-set hash of the one txid), so their delivery dedup keys never
equal those of the subtree's regular callbacks to the same URL.

#### Scenario: Late STUMP delivered before the regular one
- **WHEN** a late-registration STUMP for txid T to URL U is delivered before the subtree's regular STUMP to U
- **THEN** the regular STUMP is still delivered

### Requirement: Late /watch keeps the post-mine TTL
`Add` on an existing registration record SHALL NOT change the record's TTL.

#### Scenario: Add after mining
- **WHEN** a record carries a post-mine TTL and /watch adds a URL to it
- **THEN** the record's remaining TTL is unchanged

### Requirement: Inline STUMP delivery
callback-delivery SHALL use `CallbackTopicMessage.StumpInline` as the STUMP
payload when it is non-empty and SHALL fall back to `StumpRef` otherwise.

#### Scenario: Inline bytes present
- **WHEN** a STUMP message carries `stumpInline`
- **THEN** the delivered `stump` field is the hex encoding of those bytes and
  the stump store is not consulted

### Requirement: No cross-registrant disclosure
A STUMP served to a late registrant SHALL contain only that registrant's txid
as a txid-flagged leaf.

#### Scenario: Two registrants in one subtree
- **WHEN** URL A registers late for txid T and URL B had registered other
  txids in the same subtree
- **THEN** the STUMP sent to A flags only T
