import fs from "node:fs";
import path from "node:path";
import { PrivacyChrome } from "../../components/privacy-chrome";
import { renderPrivacyMarkdown } from "../../lib/privacy-content";

// Single source of truth: the actual policy text Ziz serves at /privacy from the
// server (server/internal/web/privacy.md). Read at build time — never copy-pasted.
const PRIVACY_MD_PATH = path.join(process.cwd(), "..", "server", "internal", "web", "privacy.md");

export default function PrivacyPage() {
  const raw = fs.readFileSync(PRIVACY_MD_PATH, "utf8");

  return <PrivacyChrome>{renderPrivacyMarkdown(raw)}</PrivacyChrome>;
}
