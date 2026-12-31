-- SPDX-License-Identifier: Apache-2.0

-- UptimeFoundry Schema Migration 006: Two-person remediation approval, rejection, and cancellation fields

ALTER TABLE remediations
    ADD COLUMN IF NOT EXISTS approved_by_second VARCHAR(128),
    ADD COLUMN IF NOT EXISTS approved_at_second TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS rejected_by VARCHAR(128),
    ADD COLUMN IF NOT EXISTS rejection_reason TEXT,
    ADD COLUMN IF NOT EXISTS cancelled_by VARCHAR(128),
    ADD COLUMN IF NOT EXISTS cancelled_at TIMESTAMPTZ;
