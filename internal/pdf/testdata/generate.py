"""Regenerate sample.pdf with Python 3 and no external packages."""

from pathlib import Path

objects = [
    b"<< /Type /Catalog /Pages 2 0 R >>",
    b"<< /Type /Pages /Count 3 /Kids [5 0 R 7 0 R 9 0 R] >>",
    b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
    b"<< /Title (Fixture <PDF>) /Author (A & B) >>",
]
for lines in [
    ["An exam-", "ple with https://example.com/."],
    ["The second page has text."],
    ["The third page has text."],
]:
    stream = b"BT /F1 12 Tf 40 700 Td " + b" 0 -14 Td ".join(
        b"(" + line.encode("ascii") + b") Tj" for line in lines
    ) + b" ET"
    objects += [
        f"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources "
        f"<< /Font << /F1 3 0 R >> >> /Contents {len(objects) + 2} 0 R >>".encode(),
        f"<< /Length {len(stream)} >>\nstream\n".encode() + stream + b"\nendstream",
    ]

pdf = bytearray(b"%PDF-1.4\n")
offsets = []
for number, obj in enumerate(objects, 1):
    offsets.append(len(pdf))
    pdf += f"{number} 0 obj\n".encode() + obj + b"\nendobj\n"
xref = len(pdf)
pdf += f"xref\n0 {len(objects) + 1}\n0000000000 65535 f \n".encode()
for offset in offsets:
    pdf += f"{offset:010d} 00000 n \n".encode()
pdf += (
    f"trailer\n<< /Size {len(objects) + 1} /Root 1 0 R /Info 4 0 R >>\n"
    f"startxref\n{xref}\n%%EOF\n"
).encode()
Path(__file__).with_name("sample.pdf").write_bytes(pdf)
