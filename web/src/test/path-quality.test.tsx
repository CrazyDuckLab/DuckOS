/**
 * DuckOS V1 — Path Quality / SD-WAN (P020) page contract.
 *
 * Pins the honest scoring view over the recorded multiwan probes:
 * per-path latency/loss from the probe ring, brownout verdicts with
 * reasons, the deterministic winner, honest "no recorded probes"
 * rows, and an honest unsupported banner without a probe source.
 */
import { describe, expect, it } from "vitest";
import { render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { PathQualityPage } from "../pages/PathQuality";
import { messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P020",
  name: "Path Quality / SD-WAN",
  route: "/wan/path-quality",
  section: "wan",
  icon: "quality",
  question: "Which WAN path is healthy right now?",
  implemented: true,
  features: "per-policy path scores from recorded probes; brownout; winner",
  packages: "agent multiwan",
  columns: "Path; latency; loss; brownout",
  filters: "policy",
  risk: "I",
  dependencies: "agent.multiwan",
  runtime: "scores the recorded multiwan probe ring",
  diagnostics: "Doctor",
  easyHint: "See WAN path quality at a glance.",
};

function snap(data: Record<string, unknown>): FetchResult<unknown> {
  return { ok: true, age: 0, data };
}

class SdwanClient extends APIClient {
  constructor(private payload: FetchResult<unknown>) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchSdwan(): Promise<FetchResult<unknown>> {
    return Promise.resolve(this.payload);
  }
}

describe("Path Quality page (P020)", () => {
  it("renders recorded evidence, brownouts and the winner", async () => {
    const view = render(
      <PathQualityPage
        page={PAGE}
        bundle={messages.en}
        client={
          new SdwanClient(
            snap({
              schemaVersion: 1,
              supported: true,
              policies: [
                {
                  id: "policy-video",
                  name: "video calls",
                  selected: "path-fiber",
                  thresholds: { latencyMs: 150, jitterMs: 30, lossPct: 5 },
                  paths: [
                    {
                      pathId: "path-fiber",
                      wan: "wan-fiber",
                      latencyMs: 12.0,
                      lossPct: 0,
                      reachable: true,
                      brownout: false,
                      selected: true,
                      evidence: "probes=20",
                    },
                    {
                      pathId: "path-lte",
                      wan: "wan-lte",
                      latencyMs: 90.0,
                      lossPct: 40,
                      reachable: true,
                      brownout: true,
                      reason: "loss > threshold",
                      selected: false,
                      evidence: "probes=10",
                    },
                  ],
                },
              ],
            }),
          )
        }
      />,
    );
    expect(await view.findByText("video calls")).toBeTruthy();
    expect(view.getByTestId("pq-lat-policy-video-path-fiber").textContent).toBe(
      "12.0 ms",
    );
    expect(view.getByTestId("pq-loss-policy-video-path-lte").textContent).toBe(
      "40%",
    );
    expect(view.getByText(/loss > threshold/)).toBeTruthy();
    expect(view.getByText("winner")).toBeTruthy();
  });

  it("renders the honest no-evidence row and unsupported banner", async () => {
    const view = render(
      <PathQualityPage
        page={PAGE}
        bundle={messages.en}
        client={
          new SdwanClient(
            snap({
              schemaVersion: 1,
              supported: true,
              policies: [
                {
                  id: "p",
                  name: "default",
                  selected: "",
                  thresholds: { latencyMs: 150, jitterMs: 30, lossPct: 5 },
                  paths: [
                    {
                      pathId: "path-x",
                      wan: "wan-x",
                      reachable: false,
                      brownout: true,
                      reason: "no recorded probes",
                      selected: false,
                      evidence: "probes=0",
                    },
                  ],
                },
              ],
            }),
          )
        }
      />,
    );
    await waitFor(() => {
      expect(view.getByText(/no recorded probes/)).toBeTruthy();
    });
    const lat = view.getByTestId("pq-lat-p-path-x");
    expect(lat.textContent).toBe("—");
  });

  it("is honestly unavailable without a probe source", async () => {
    const view = render(
      <PathQualityPage
        page={PAGE}
        bundle={messages.en}
        client={
          new SdwanClient(
            snap({
              schemaVersion: 1,
              supported: false,
              reason: "no recorded-probe source is wired",
            }),
          )
        }
      />,
    );
    await waitFor(() => {
      expect(view.getByText(/no recorded-probe source is wired/)).toBeTruthy();
    });
  });
});
