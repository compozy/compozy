/** A PDF in the page area. The page is paper: it stays white in both themes. */
import { Download, Minus, Plus } from "@compozy/ui/icons";
import { useState } from "react";
import { Button } from "@compozy/ui";

const LINES = [
  ["Alpine daypack, Graphite, 18 L", "$128.00"],
  ["Standard shipping", "$8.00"],
  ["Tax", "$0.00"],
] as const;

function Paper({ zoom }: { zoom: number }) {
  return (
    <article
      className="mx-auto aspect-[1/1.414] w-150 max-w-full origin-top bg-white p-12 text-[14px] leading-relaxed text-[#27303a] shadow-pop"
      style={{ zoom: zoom / 100 }}
    >
      <header className="flex items-start justify-between">
        <h1 className="text-[22px] font-semibold text-[#121820]">Receipt</h1>
        <p className="text-right">
          Northstar Supply
          <br />
          Order 4102
        </p>
      </header>
      <p className="mt-8">
        Casey Morgan
        <br />
        128 Juniper Lane
        <br />
        Portland, OR 97205
      </p>
      <table className="mt-8 w-full text-[14px] text-[#27303a]">
        <tbody>
          {LINES.map(([label, price]) => (
            <tr key={label} className="border-b border-[#e3e6ea]">
              <td className="py-2.5">{label}</td>
              <td className="py-2.5 text-right tabular-nums">{price}</td>
            </tr>
          ))}
          <tr className="font-semibold text-[#121820]">
            <td className="py-3">Total</td>
            <td className="py-3 text-right tabular-nums">$136.00</td>
          </tr>
        </tbody>
      </table>
    </article>
  );
}

export function PdfPage({ onDownload }: { onDownload: () => void }) {
  const [zoom, setZoom] = useState(100);
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex h-10 shrink-0 items-center gap-1 border-b border-line px-3 text-small-body">
        <span className="min-w-0 flex-1 truncate">receipt-4102.pdf</span>
        <Button
          size="icon-sm"
          variant="quiet"
          aria-label="Zoom out"
          disabled={zoom <= 50}
          onClick={() => setZoom(zoom - 25)}
        >
          <Minus />
        </Button>
        <span className="w-11 text-center text-meta tabular-nums">{zoom}%</span>
        <Button
          size="icon-sm"
          variant="quiet"
          aria-label="Zoom in"
          disabled={zoom >= 200}
          onClick={() => setZoom(zoom + 25)}
        >
          <Plus />
        </Button>
        <Button size="sm" variant="secondary" className="ml-2" onClick={onDownload}>
          <Download />
          Download
        </Button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto bg-sunken p-6">
        <Paper zoom={zoom} />
      </div>
    </div>
  );
}
