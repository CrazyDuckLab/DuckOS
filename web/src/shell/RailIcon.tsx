import type { IconName } from "../icons";

// Larger silhouettes for the seven top-level destinations. Page icons
// stay on the original 24-unit grid for detail within each section.
const symbols = {
  network: (
    <>
      <rect x="8" y="2.75" width="8" height="5.5" rx="1.5" />
      <path d="M12 8.5v4m-7 3v-3h14v3" />
      <rect x="2" y="15.5" width="6" height="5.5" rx="1.3" />
      <rect x="16" y="15.5" width="6" height="5.5" rx="1.3" />
    </>
  ),
  routes: (
    <>
      <path d="M6 17V9a3 3 0 0 1 3-3h11m-4-4 4 4-4 4M6 14h10a3 3 0 0 1 3 3v4m-4-4 4 4 4-4" />
      <circle cx="6" cy="19.5" r="2.5" />
    </>
  ),
  security: (
    <>
      <path d="M12 2.2 20.25 5v6.2C20.25 16 17 20 12 22c-5-2-8.25-6-8.25-10.8V5Z" />
      <path d="m8.6 11.6 2.4 2.5 4.7-5" />
    </>
  ),
  vpn: (
    <>
      <path d="M2.5 19.5v-6a9.5 9.5 0 1 1 19 0v6h-5V13a4.5 4.5 0 1 0-9 0v6Z" />
      <path d="M12 16v1m0 3v1" />
    </>
  ),
  services: (
    <>
      <rect x="3" y="3" width="7.25" height="7.25" rx="1.9" />
      <rect x="3" y="13.75" width="7.25" height="7.25" rx="1.9" />
      <rect x="13.75" y="13.75" width="7.25" height="7.25" rx="1.9" />
      <path d="M17.4 3v7.25M13.75 6.6H21" />
    </>
  ),
  system: (
    <>
      <path d="M3 5h4m4 0h10M3 12h10m4 0h4M3 19h4m4 0h10" />
      <circle cx="9" cy="5" r="2.2" />
      <circle cx="15" cy="12" r="2.2" />
      <circle cx="9" cy="19" r="2.2" />
    </>
  ),
  monitor: (
    <>
      <rect x="2.25" y="3.5" width="19.5" height="15" rx="3" />
      <path d="M2.5 12h5l2.5-5 3.5 8 2.2-4h5.8M9 21.5h6" />
    </>
  ),
  panel: (
    <>
      <rect x="2.5" y="3.5" width="19" height="17" rx="3" />
      <path d="M9 4v16m7-11-3 3 3 3" />
    </>
  ),
} satisfies Partial<Record<IconName | "panel", React.ReactNode>>;
export function RailIcon({ name }: { name: keyof typeof symbols }) {
  return (
    <svg
      className="duck-icon"
      aria-hidden="true"
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {symbols[name]}
    </svg>
  );
}
