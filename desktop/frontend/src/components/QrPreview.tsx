import { useEffect, useState } from 'react';
import QRCode from 'qrcode';

interface QrPreviewProps {
  value: string;
  size?: number;
}

export function QrPreview({ value, size = 180 }: QrPreviewProps) {
  const [svgMarkup, setSvgMarkup] = useState<string>('');

  useEffect(() => {
    let active = true;
    if (!value) {
      setSvgMarkup('');
      return;
    }
    QRCode.toString(value, {
      type: 'svg',
      width: size,
      margin: 3,
      errorCorrectionLevel: 'M',
      color: {
        dark: '#090909',
        light: '#F5F5F5',
      },
    })
      .then((svg) => {
        if (active) setSvgMarkup(svg);
      })
      .catch(() => {
        if (active) setSvgMarkup('');
      });
    return () => {
      active = false;
    };
  }, [value, size]);

  if (!svgMarkup) {
    return (
      <div
        className="flex items-center justify-center rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] text-xs text-[var(--text-secondary)]"
        style={{ width: size, height: size }}
      >
        Generating QR…
      </div>
    );
  }

  return (
    <div
      className="inline-block overflow-hidden rounded border border-[var(--border-subtle)] bg-[#F5F5F5] p-1.5"
      role="img"
      aria-label="Bridge device pairing QR code"
      dangerouslySetInnerHTML={{ __html: svgMarkup }}
    />
  );
}
