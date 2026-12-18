import { expect, test, type Page } from "@playwright/test";

interface ErrorCollector {
  consoleErrors: string[];
  pageErrors: string[];
  httpErrors: string[];
  assertClean: () => void;
}

function attachErrorCollector(page: Page): ErrorCollector {
  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  const httpErrors: string[] = [];

  page.on("console", (msg) => {
    if (msg.type() === "error") {
      consoleErrors.push(msg.text());
    }
  });
  page.on("pageerror", (err) => {
    pageErrors.push(err.message);
  });
  page.on("response", (res) => {
    if (res.status() >= 400) {
      httpErrors.push(`${res.status()} ${res.request().method()} ${res.url()}`);
    }
  });

  return {
    consoleErrors,
    pageErrors,
    httpErrors,
    assertClean() {
      expect(consoleErrors, `Console-Fehler gefunden:\n${consoleErrors.join("\n")}`).toEqual([]);
      expect(pageErrors, `Page-Errors gefunden:\n${pageErrors.join("\n")}`).toEqual([]);
      expect(httpErrors, `HTTP-Fehler (>= 400) gefunden:\n${httpErrors.join("\n")}`).toEqual([]);
    },
  };
}

async function navTo(page: Page, label: string, expectedPath: string) {
  await page.locator(".leiste").getByRole("link", { name: label, exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`${expectedPath.replace("/", "\\/")}(?:$|\\?|/)`));
}

test.describe("skanu E2E", () => {
  test("durchläuft alle 9 Seiten über die Navigation ohne Fehler", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/");

    const seiten: { name: string; path: string; heading: string }[] = [
      { name: "Scan", path: "/", heading: "Scan" },
      { name: "Workflows", path: "/workflows", heading: "Workflows" },
      { name: "Agents", path: "/agents", heading: "Agents" },
      { name: "Knowledge Base", path: "/knowledge", heading: "Knowledge Base" },
      { name: "Audit Log", path: "/audit", heading: "Audit Log" },
      { name: "Chat", path: "/chat", heading: "Chat" },
      { name: "Export", path: "/export", heading: "Export" },
      { name: "Database", path: "/database", heading: "Database" },
      { name: "Settings", path: "/settings", heading: "Settings" },
    ];

    for (const s of seiten) {
      await navTo(page, s.name, s.path);
      await expect(page.getByRole("heading", { level: 1, name: s.heading })).toBeVisible();
      await expect(page.locator(".hinweis-fehler")).toHaveCount(0);
    }

    errors.assertClean();
  });

  test("Scannen: Upload-Zone, Live verbunden und kein Fehlerbanner", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/");

    await expect(page.locator(".sc-ablage")).toBeVisible();
    await expect(page.getByText("Drop documents here")).toBeVisible();
    await expect(page.getByRole("button", { name: "Choose files" })).toBeVisible();
    await expect(page.locator(".leiste-zustand")).toContainText("Live connected");
    await expect(page.locator(".hinweis-fehler")).toHaveCount(0);

    errors.assertClean();
  });

  test("Workflows: Graph sichtbar, Standard-Pipeline oder bisherige Typ-Tabs", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/workflows");
    await expect(page.locator(".wf-knoten").first()).toBeVisible();

    const pipeline = page.getByRole("tab", { name: /^Dokumenten-Pipeline|^Document Pipeline/ });
    const einzeln = page.locator(".wf-auswahl-einzeln");
    const legacy = page.locator("details.wf-legacy");
    if ((await pipeline.count()) > 0) {
      await pipeline.click();
      await expect(pipeline).toHaveAttribute("aria-selected", "true");
      await expect(page.locator(".wf-knoten").first()).toBeVisible();
    } else if ((await einzeln.count()) > 0) {
      await expect(einzeln).toBeVisible();
      await expect(einzeln.locator(".wf-auswahl-name")).not.toHaveText("");
      await expect(page.locator(".wf-knoten").first()).toBeVisible();
      if ((await legacy.count()) > 0) {
        await expect(legacy).toBeVisible();
        await expect(page.locator(".wf-legacy-liste")).toBeHidden();
        await expect(page.getByRole("tab", { name: /^Rechnung|^Invoice|^Kassenbon/ })).toHaveCount(0);
      }
    }

    const tabs = ["Rechnung", "Kassenbon", "Brief", "Sonstiges"];
    let typTabs = 0;
    for (const tabName of tabs) {
      const tab = page.getByRole("tab", { name: new RegExp(`^${tabName}`) });
      if ((await tab.count()) === 0) continue;
      typTabs++;
      await expect(tab).toBeVisible();
      await tab.click();
      await expect(tab).toHaveAttribute("aria-selected", "true");
      const nodes = page.locator(".wf-knoten");
      await expect(nodes.first()).toBeVisible();
      expect(await nodes.count()).toBeGreaterThan(0);
      await expect(page.getByText("Trigger: Rahmen stabil")).toBeVisible();
    }
    if (typTabs === 0 && (await pipeline.count()) === 0) {
      await expect(einzeln).toBeVisible();
    }
    await expect(page.locator(".wf-knoten").first()).toBeVisible();

    const weit = (await page.locator(".wf-form-weiche, .wf-ast").count()) > 0;
    const hatBand = (await page.locator(".wf-knoten", { hasText: "Trigger: Rahmen stabil" }).count()) > 0;
    if (weit) {
      // Typ-Äste und wegstehende Prüf-Äste liegen vollständig im Ausschnitt.
      await expect.poll(async () => {
        const flaeche = await page.locator(".wf-leinwand .react-flow").boundingBox();
        const knoten = page.locator(".react-flow__node");
        const n = await knoten.count();
        if (!flaeche || !n) return false;
        for (let i = 0; i < n; i++) {
          const box = await knoten.nth(i).boundingBox();
          if (!box || box.width < 2) continue;
          if (box.x < flaeche.x - 8) return false;
          if (box.y < flaeche.y - 8) return false;
          if (box.x + box.width > flaeche.x + flaeche.width + 8) return false;
          if (box.y + box.height > flaeche.y + flaeche.height + 8) return false;
        }
        return true;
      }).toBe(true);
    } else if (hatBand) {
      // Oberste Reihe, Segmentieren und der Supernode liegen im Ausschnitt, nicht darüber.
      await expect.poll(async () => {
        const flaeche = await page.locator(".wf-leinwand .react-flow").boundingBox();
        if (!flaeche) return false;
        const ziele = [
          page.locator(".wf-knoten", { hasText: "Trigger: Rahmen stabil" }).first(),
          page.locator(".wf-knoten", { hasText: "Segmentieren" }).first(),
          page.locator(".wf-supernode", { hasText: "Nachbearbeitung" }).first(),
        ];
        for (const ziel of ziele) {
          const box = await ziel.boundingBox();
          if (!box) return false;
          if (box.y < flaeche.y - 1) return false;
          if (box.y + box.height > flaeche.y + flaeche.height + 1) return false;
        }
        return true;
      }).toBe(true);
    }

    // Supernode und periphere Trigger nur, wenn der Server sie schon liefert.
    // Ältere Fassungen ohne `groups` bleiben unverändert und dürfen hier nicht scheitern.
    const rechnung = page.getByRole("tab", { name: /^Rechnung/ });
    if ((await rechnung.count()) > 0) await rechnung.click();
    const nodes = page.locator(".wf-knoten");
    await expect(nodes.first()).toBeVisible();
    const aufklappen = page.getByRole("button", { name: "Aufklappen" });
    const zuklappen = page.getByRole("button", { name: "Zuklappen" });
    if ((await aufklappen.count()) > 0) {
      const vorher = await nodes.count();
      await aufklappen.first().click();
      await expect(zuklappen.first()).toBeVisible();
      await expect.poll(async () => nodes.count()).toBeGreaterThan(vorher);
      await zuklappen.first().click();
      await expect(page.locator(".wf-supernode").first()).toBeVisible();
    } else if ((await zuklappen.count()) > 0) {
      const vorher = await nodes.count();
      await zuklappen.first().click();
      await expect(page.locator(".wf-supernode").first()).toBeVisible();
      await expect.poll(async () => nodes.count()).toBeLessThan(vorher);
      await aufklappen.first().click();
      await expect(zuklappen.first()).toBeVisible();
    }
    const passiv = page.locator(".wf-eingang-passiv");
    if ((await passiv.count()) > 0) {
      await expect(passiv.first()).toContainText("passiv");
    }

    errors.assertClean();
  });

  test("Agenten: alle 4 Agenten-Karten mit grok-4.7 sichtbar", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/agents");

    const karten = page.locator(".ag-karte");
    await expect(karten).toHaveCount(4);
    for (let i = 0; i < 4; i++) {
      await expect(karten.nth(i)).toContainText("grok-4.7");
    }

    errors.assertClean();
  });

  test("Wissensbasis: Dokument öffnen, Bildfassungen wechseln und Felder prüfen", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/knowledge");

    const ersteZeile = page.locator(".kb-zeile").first();
    await expect(ersteZeile).toBeVisible();
    await ersteZeile.click();

    await expect(page.locator(".kb-dok")).toBeVisible();
    // Dokumentkopf zeigt sauberes Leerzeichen zwischen „abgelegt“ und Datum
    const abgelegt = page.locator(".kb-dok-abgelegt");
    await expect(abgelegt).toBeVisible();
    await expect(abgelegt).toContainText(/^abgelegt \d{2}\.\d{2}\.\d{4}/);

    // Bildfassungen: Original, Bereinigt, Markiert
    for (const tabName of ["Original", "Bereinigt", "Markiert"]) {
      const tab = page.getByRole("tab", { name: tabName, exact: true });
      await expect(tab).toBeVisible();
      await tab.click();
      await expect(tab).toHaveAttribute("aria-selected", "true");

      const img = page.locator(".kb-blatt img");
      await expect(img).toBeVisible();
      await expect
        .poll(async () => img.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth > 0))
        .toBe(true);
    }

    // Extrahierte Felder sichtbar (und bei 1280x800 gleichzeitig mit Bild im Blickfeld)
    const feldZeilen = page.locator(".kb-felder tbody tr");
    await expect(feldZeilen.first()).toBeVisible();
    expect(await feldZeilen.count()).toBeGreaterThan(0);

    const feldBox = await feldZeilen.first().boundingBox();
    expect(feldBox).not.toBeNull();
    expect(feldBox!.y).toBeLessThan(800);

    errors.assertClean();
  });

  test("Protokoll: beide Hash-Ketten geprüft und Filter funktional", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/audit");

    const kette = page.locator(".pr-kette");
    await expect(kette).toContainText("Knowledge base chain checked:");
    await expect(kette).toContainText("App chain checked:");
    await expect(page.locator(".pr-kette-bruch")).toHaveCount(0);

    // Urheber-Spalte breit genug, sodass auch „Workflow … · Fassung …“ nicht abgeschnitten wird
    const urheberZellen = page.locator(".pr-wer");
    await expect(urheberZellen.first()).toBeVisible();
    const abgeschnitten = await urheberZellen.evaluateAll((els) =>
      els.some((el) => el.scrollWidth > el.clientWidth + 1),
    );
    expect(abgeschnitten).toBe(false);

    // Filter nach Quelle wechseln und wieder leeren
    const quelleSelect = page.getByLabel("Source");
    await quelleSelect.selectOption("kb");
    await expect(page).toHaveURL(/source=kb/);
    await expect(page.locator(".pr-eintrag").first()).toBeVisible();

    await quelleSelect.selectOption("app");
    await expect(page).toHaveURL(/source=app/);
    await expect(page.locator(".pr-eintrag").first()).toBeVisible();

    await page.getByRole("button", { name: "Clear filters" }).click();
    await expect(page).not.toHaveURL(/source=/);

    errors.assertClean();
  });

  test("Chat: Starter-Fragen sichtbar und Eingabefeld bedienbar", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/chat");

    await expect(page.getByRole("heading", { name: "Ask your Knowledge Base" })).toBeVisible();
    const beispiele = page.locator(".ch-beispiel");
    expect(await beispiele.count()).toBeGreaterThanOrEqual(3);

    // Einstiegskarte hat dieselbe Breite und Zentrierung wie das Eingabeformular unten
    const startBox = await page.locator(".ch-start").boundingBox();
    const formBox = await page.locator(".ch-form").boundingBox();
    expect(startBox).not.toBeNull();
    expect(formBox).not.toBeNull();
    expect(Math.abs(startBox!.width - formBox!.width)).toBeLessThanOrEqual(2);
    expect(Math.abs(startBox!.x - formBox!.x)).toBeLessThanOrEqual(2);

    const eingabe = page.locator("#ch-eingabe");
    await expect(eingabe).toBeVisible();
    await expect(eingabe).toBeEnabled();

    const sendenBtn = page.getByRole("button", { name: "Send" });
    await expect(sendenBtn).toBeDisabled();

    await eingabe.fill("Wie viele Rechnungen sind abgelegt?");
    await expect(eingabe).toHaveValue("Wie viele Rechnungen sind abgelegt?");
    await expect(sendenBtn).toBeEnabled();

    await eingabe.fill("");
    await expect(sendenBtn).toBeDisabled();

    errors.assertClean();
  });

  test("Export: Vorschautabelle mit Zeilen sowie CSV- und XLSX-Buttons", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/export");

    await expect(page.getByRole("button", { name: "Download CSV" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Download CSV" })).toBeEnabled();
    await expect(page.getByRole("button", { name: "Download XLSX" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Download XLSX" })).toBeEnabled();

    const vorschauZeilen = page.locator(".ex-vorschau-tabelle tbody tr");
    await expect(vorschauZeilen.first()).toBeVisible();
    expect(await vorschauZeilen.count()).toBeGreaterThan(0);

    errors.assertClean();
  });

  test("Datenbank: Typenliste und Roh-Tabelle mit Zeilen sichtbar", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/database");

    const typen = page.locator('.db-typen-liste [role="option"]');
    await expect(typen.first()).toBeVisible();
    expect(await typen.count()).toBeGreaterThanOrEqual(4);

    const tabellenZeilen = page.locator(".db-tabelle tbody tr");
    await expect(tabellenZeilen.first()).toBeVisible();
    expect(await tabellenZeilen.count()).toBeGreaterThan(0);

    errors.assertClean();
  });

  test("Einstellungen: maskierte Schlüssel, Modelle und alle 4 Anbindungen verbunden", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/settings");

    const maskierte = page.locator(".ei-maskiert code");
    await expect(maskierte).toHaveCount(2);
    await expect(maskierte.nth(0)).toContainText("••••");
    await expect(maskierte.nth(1)).toContainText("••••");

    await expect(page.locator("#ei-visionModel")).toHaveValue("d1.3-ultra");
    await expect(page.locator("#ei-llmModel")).toHaveValue("grok-4.7");

    const dienste = page.locator(".ei-dienst");
    await expect(dienste).toHaveCount(4);
    for (let i = 0; i < 4; i++) {
      await expect(dienste.nth(i)).toContainText("Connected");
    }

    errors.assertClean();
  });

  test("Dunkelmodus: Umschalter wechselt Theme sauber hin und zurück", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/");

    const html = page.locator("html");
    await expect(html).toHaveAttribute("data-theme", "light");

    await page.getByRole("button", { name: "Dark theme" }).click();
    await expect(html).toHaveAttribute("data-theme", "dark");
    await expect(page.getByRole("button", { name: "Light theme" })).toBeVisible();

    await page.getByRole("button", { name: "Light theme" }).click();
    await expect(html).toHaveAttribute("data-theme", "light");
    await expect(page.getByRole("button", { name: "Dark theme" })).toBeVisible();

    errors.assertClean();
  });

  test("Sprache: EN | DE schaltet Navigation und Seitentitel", async ({ page }) => {
    const errors = attachErrorCollector(page);
    await page.goto("/");
    await expect(page.getByRole("heading", { level: 1, name: "Scan" })).toBeVisible();
    await expect(page.locator(".leiste").getByRole("link", { name: "Knowledge Base", exact: true })).toBeVisible();

    await page.locator(".leiste").getByRole("button", { name: "DE", exact: true }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Scannen" })).toBeVisible();
    await expect(page.locator(".leiste").getByRole("link", { name: "Wissensbasis", exact: true })).toBeVisible();
    await expect(page.getByText("Belege hierher ziehen")).toBeVisible();

    await page.locator(".leiste").getByRole("button", { name: "EN", exact: true }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Scan" })).toBeVisible();
    await expect(page.getByText("Drop documents here")).toBeVisible();

    await page.goto("/settings");
    await expect(page.getByRole("heading", { name: "Language", exact: true })).toBeVisible();
    await page.getByRole("region", { name: "Language" }).getByRole("button", { name: /DE/ }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Einstellungen" })).toBeVisible();

    await page.locator(".leiste").getByRole("button", { name: "ES", exact: true }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Ajustes" })).toBeVisible();
    await page.locator(".leiste").getByRole("button", { name: "FR", exact: true }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Paramètres" })).toBeVisible();
    await page.locator(".leiste").getByRole("button", { name: "ZH", exact: true }).click();
    await expect(page.getByRole("heading", { level: 1, name: "设置" })).toBeVisible();
    await page.locator(".leiste").getByRole("button", { name: "EN", exact: true }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Settings" })).toBeVisible();

    errors.assertClean();
  });
});
