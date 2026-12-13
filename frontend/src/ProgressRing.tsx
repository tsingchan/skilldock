// A single arc makes motion visible even at toolbar size. Rotate the
// fixed-size wrapper so WebView2 and WebKit share the same pivot point.
export function ProgressRing() {
  return <span className="check-indicator" aria-hidden="true">
    <svg viewBox="0 0 20 20" width="100%" height="100%" fill="none" stroke="currentColor" strokeWidth="2.6">
      <circle cx="10" cy="10" r="8" opacity=".19" />
      <circle cx="10" cy="10" r="8" strokeDasharray="18 33" strokeLinecap="round" transform="rotate(-90 10 10)" />
    </svg>
  </span>;
}
