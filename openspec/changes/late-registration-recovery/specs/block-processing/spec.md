# block-processing (delta)

## MODIFIED Requirements

### Requirement: Mark registrations mined after block processing
When registered txids are found in a block's subtree and `postMineTTLSec` is
greater than zero, the block subtree processor SHALL set the post-mine TTL on
each txid's registration record. When `block.lateRegistrationRecovery` is
enabled it SHALL, in that same batched write, record a mined mark on each
record consisting of the block hash, block height, subtree index and a
BRC-0074 STUMP containing exactly that txid as a txid leaf. After the write it
SHALL read the marked txids' registrations once more and SHALL serve any
callback URL absent from the subtree's callback groups with the STUMP and
BLOCK_PROCESSED pair defined by late-registration-recovery. The re-read SHALL
NOT run on a `/reprocess` (URL-scoped) run.

#### Scenario: Mark written with the TTL
- **WHEN** registered txids are found in a block's subtree, postMineTTLSec > 0
  and recovery is enabled
- **THEN** each registration record receives the post-mine TTL and the mined
  mark in one batch operation per chunk, with no additional round trip, and
  the mark's STUMP equals a STUMP built from the subtree for that txid alone

#### Scenario: Registration landed during processing
- **WHEN** a /watch for a txid in the subtree is stored after the subtree's
  registration lookup and before the mark write
- **THEN** the post-write re-read finds the new URL and the worker publishes
  STUMP and BLOCK_PROCESSED to it; URLs already in the callback groups are
  not served again

#### Scenario: Recovery disabled
- **WHEN** `block.lateRegistrationRecovery` is false
- **THEN** only the post-mine TTL is written, no mark is recorded and no
  re-read runs (the pre-existing behavior)
