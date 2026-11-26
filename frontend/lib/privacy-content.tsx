import type { ReactNode } from "react";

type Block =
  | { type: "heading"; text: string }
  | { type: "paragraph"; text: string }
  | { type: "list"; items: string[] }
  | { type: "table"; header: string[]; rows: string[][] };

function splitTableRow(line: string): string[] {
  const trimmed = line.trim().replace(/^\|/, "").replace(/\|$/, "");
  return trimmed.split("|").map((cell) => cell.trim());
}

function isTableSeparator(line: string): boolean {
  return /^\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?$/.test(line.trim());
}

/** Minimal markdown parser for server/internal/web/privacy.md's subset: ## headings, paragraphs, "- " lists, GFM tables. */
function parsePrivacyMarkdown(markdown: string): Block[] {
  const lines = markdown.replace(/\r\n/g, "\n").split("\n");
  const blocks: Block[] = [];
  let i = 0;

  // The page renders its own translated <h1>, so skip the document's own "# Title".
  if (lines[i]?.startsWith("# ")) i++;

  while (i < lines.length) {
    const line = lines[i];

    if (!line.trim()) {
      i++;
      continue;
    }

    if (line.startsWith("## ")) {
      blocks.push({ type: "heading", text: line.slice(3).trim() });
      i++;
      continue;
    }

    if (line.trim().startsWith("|")) {
      const header = splitTableRow(line);
      if (i + 1 < lines.length && isTableSeparator(lines[i + 1])) {
        i += 2;
        const rows: string[][] = [];
        while (i < lines.length && lines[i].trim().startsWith("|")) {
          rows.push(splitTableRow(lines[i]));
          i++;
        }
        blocks.push({ type: "table", header, rows });
        continue;
      }
      blocks.push({ type: "paragraph", text: line.trim() });
      i++;
      continue;
    }

    if (line.trim().startsWith("- ")) {
      const items: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith("- ")) {
        items.push(lines[i].trim().slice(2).trim());
        i++;
      }
      blocks.push({ type: "list", items });
      continue;
    }

    blocks.push({ type: "paragraph", text: line.trim() });
    i++;
  }

  return blocks;
}

export function renderPrivacyMarkdown(markdown: string): ReactNode {
  return parsePrivacyMarkdown(markdown).map((block, i) => {
    switch (block.type) {
      case "heading":
        return <h2 key={i}>{block.text}</h2>;
      case "paragraph":
        return (
          <p className={block.text.startsWith("Черновик") ? "privacy-draft-note" : undefined} key={i}>
            {block.text}
          </p>
        );
      case "list":
        return (
          <ul key={i}>
            {block.items.map((item, j) => (
              <li key={j}>{item}</li>
            ))}
          </ul>
        );
      case "table":
        return (
          <div className="table-scroll" key={i}>
            <table>
              <thead>
                <tr>
                  {block.header.map((cell, j) => (
                    <th key={j}>{cell}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {block.rows.map((row, j) => (
                  <tr key={j}>
                    {row.map((cell, k) => (
                      <td key={k}>{cell}</td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        );
    }
  });
}
