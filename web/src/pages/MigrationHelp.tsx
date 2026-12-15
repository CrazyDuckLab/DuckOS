/**
 * DuckOS V1 — Migration Help (P078) page.
 *
 * Renders the migration guidance the platform actually supports:
 * which source formats the /api/v1/migrate analysis parses, what the
 * analysis returns, which intents apply, and what stays out of scope.
 * A static, contract-accurate reference — the interactive analysis
 * lives on P075.
 */
import { PageFrame } from "../components/PageFrame";
import { RuntimeEvidencePanel } from "../components/forms/Panels";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";

export function MigrationHelpPage({
  page,
  bundle,
}: {
  page: PageMeta;
  bundle: Messages;
  client?: unknown;
}) {
  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        title="Migration workflow"
        rows={[
          {
            key: "1. analyze",
            value: "upload the source config on P075 (read-only)",
          },
          {
            key: "2. review",
            value: "parsed items, intents, confidence per item",
          },
          {
            key: "3. apply",
            value: "canonical Safe Apply objects, step by step",
          },
          {
            key: "4. verify",
            value: "Doctor + runtime readback after each apply",
          },
        ]}
      />
      <div className="v1-card">
        <div className="card-head">
          <h3>What the analyzer understands</h3>
        </div>
        <ul className="v1-fs-sm">
          <li>
            <span className="v1-mono">mikrotik</span>,{" "}
            <span className="v1-mono">openwrt-uci</span>,{" "}
            <span className="v1-mono">linux-interfaces</span>,{" "}
            <span className="v1-mono">kerio</span> and{" "}
            <span className="v1-mono">vyos</span> configuration trees
          </li>
          <li>
            unknown formats parse with reduced confidence or are refused with a
            canonical <span className="v1-mono">unknown</span> verdict — never
            guessed
          </li>
          <li>
            every parsed item carries its line, raw text, resolved intent and
            target — nothing is applied blind
          </li>
        </ul>
      </div>
      <div className="v1-card">
        <div className="card-head">
          <h3>What is out of scope</h3>
        </div>
        <ul className="v1-fs-sm">
          <li>
            direct config import: DuckOS applies changes only through validated
            candidates (Safe Apply) — never by copying files
          </li>
          <li>
            vendor features with no DuckOS counterpart surface as
            <span className="v1-mono"> unsupported </span> items with a note,
            not silently dropped
          </li>
          <li>
            secrets from the source config are never migrated: credentials are
            re-issued into the vault
          </li>
        </ul>
      </div>
      <p className="v1-subtle v1-fs-xs">
        This page is a reference for the workflow; the interactive analysis is
        on Migrations (P075).
      </p>
    </PageFrame>
  );
}
