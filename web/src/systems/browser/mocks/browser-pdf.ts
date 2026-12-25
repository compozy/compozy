/** A one-page receipt. The file is small enough to build from text. */
const lines: readonly [text: string, x: number, y: number, size: number][] = [
  ["Receipt", 56, 712, 24],
  ["Northstar Supply", 400, 720, 12],
  ["Order 4102", 400, 702, 12],
  ["Casey Morgan", 56, 640, 12],
  ["128 Juniper Lane", 56, 622, 12],
  ["Portland, OR 97205", 56, 604, 12],
  ["Alpine daypack, Graphite, 18 L", 56, 540, 12],
  ["$128.00", 480, 540, 12],
  ["Standard shipping", 56, 512, 12],
  ["$8.00", 480, 512, 12],
  ["Total", 56, 472, 14],
  ["$136.00", 480, 472, 14],
];

function buildPdf() {
  const content = lines
    .map(([text, x, y, size]) => `BT /F1 ${size} Tf ${x} ${y} Td (${text}) Tj ET`)
    .join("\n");
  const objects = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
    "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
    `<< /Length ${content.length} >>\nstream\n${content}\nendstream`,
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
  ];
  let file = "%PDF-1.4\n";
  const offsets = objects.map((body, index) => {
    const offset = file.length;
    file += `${index + 1} 0 obj\n${body}\nendobj\n`;
    return String(offset).padStart(10, "0") + " 00000 n \n";
  });
  const xref = file.length;
  file += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${offsets.join("")}`;
  file += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF`;
  return new Blob([file], { type: "application/pdf" });
}

export const pdfFixture = { name: "receipt-4102.pdf", file: buildPdf() };
