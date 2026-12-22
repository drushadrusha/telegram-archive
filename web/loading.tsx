import type React from "react";
export function Loading({ children }: { children: React.ReactNode }) {
  return (
    <span className="busyLine" role="status">
      <span className="spinner" aria-hidden="true" />
      {children}
    </span>
  );
}
