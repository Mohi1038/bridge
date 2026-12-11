interface BridgeLogoProps {
  size?: number;
}

export function BridgeLogo({ size = 24 }: BridgeLogoProps) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      aria-hidden="true"
      className="shrink-0"
    >
      <rect x="0.5" y="0.5" width="23" height="23" rx="5.5" fill="#151515" stroke="#292929" />
      <path d="M5.3 10.4 H8.0 L11.4 6.9 H15.8 L17.3 8.3 L16.6 9.0 H12.3 L8.8 12.5 H6.5 L5.3 11.3 Z" fill="#F5F5F5" />
      <path d="M18.7 13.6 H16.0 L12.6 17.1 H8.2 L6.7 15.7 L7.4 15.0 H11.7 L15.2 11.5 H17.5 L18.7 12.7 Z" fill="#F5F5F5" />
      <circle cx="12" cy="12" r="1.15" fill="#2E9E6B" />
    </svg>
  );
}
