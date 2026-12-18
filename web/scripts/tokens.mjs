// Übernimmt die Gestaltungswerte und Logos von D1 aus brand/ in die Oberfläche.
// brand/ bleibt die einzige Quelle; die Kopien hier werden nie von Hand geändert.
import { copyFileSync, existsSync, mkdirSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const web = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const brand = resolve(web, "..", "brand");
const paare = [
  ["tokens.css", "src/styles/tokens.css"],
  ["mark.svg", "src/assets/mark.svg"],
  ["mark-dunkel.svg", "src/assets/mark-dunkel.svg"],
  ["wortmarke.svg", "src/assets/wortmarke.svg"],
];
for (const [von, nach] of paare) {
  const quelle = resolve(brand, von);
  if (!existsSync(quelle)) continue;
  const ziel = resolve(web, nach);
  mkdirSync(dirname(ziel), { recursive: true });
  copyFileSync(quelle, ziel);
}
