package agent

import "time"

const (
	agentChat    = "dokumenten-chat"
	agentAnalyst = "workflow-analyst"
	agentKurator = "schema-kurator"
	agentExport  = "export-berater"
)

// buildAgents defines the four agents. The tool list of each agent is its
// tool boundary: the loop refuses every other tool name.
func (s *Service) buildAgents() []*Agent {
	return []*Agent{
		{
			Name:        agentAnalyst,
			Label:       "Workflow-Analyst",
			Description: "Liest Laufstatistik und Rückfragen und verbessert den Workflow eines Dokumententyps. Kleine Änderungen gelten sofort, große warten auf Bestätigung.",
			System:      promptAnalyst,
			Trigger:     []string{"Knopf „Jetzt analysieren“", "nach jedem 5. Lauf eines Typs", "nach einer beantworteten Rückfrage", "Decision-Gate (d1.3-ultra) ab Sicherheit 0,65", "Schema erweitert"},
			Tools: []Tool{
				s.toolLaeufeStatistik(), s.toolRueckfragenLesen(), s.toolWorkflowLesen(),
				s.toolBausteineAuflisten(), s.toolWorkflowAenderung(),
			},
		},
		{
			Name:        agentChat,
			Label:       "Dokumenten-Chat",
			Description: "Beantwortet Fragen zu den abgelegten Dokumenten, rechnet exakt und belegt jede Aussage mit Dokument und Feld. Liest nur.",
			System:      promptChat,
			Trigger:     []string{"Nachricht im Chat"},
			Citations:   true,
			Tools:       []Tool{s.toolKBSchema(), s.toolKBSuchen(), s.toolKBDokumentLesen(), s.toolKBAuswerten()},
		},
		{
			Name:        agentKurator,
			Label:       "Schema-Kurator",
			Description: "Prüft unbekannte Felder und den Sammeltyp „sonstiges“. Legt eigenständige neue Dokumenttypen selbst an (nur hinzufügend, protokolliert); Feldergänzungen und Umbenennungen warten auf Bestätigung. Löscht nie.",
			System:      promptKurator,
			// Der Kurator liest viele Dokumente und legt mehrere Typen in einer
			// Runde an; ein Denkmodell braucht dafür deutlich über 90 Sekunden.
			Timeout: 420 * time.Second,
			Trigger: []string{"Knopf „Schema prüfen“", "Dokument mit unbekannten Feldern abgelegt", "Decision-Gate (d1.3-ultra) ab Sicherheit 0,65"},
			Tools:   []Tool{s.toolKBSchema(), s.toolKBSuchen(), s.toolKBUnbekannteFelder(), s.toolKBDokumentLesen(), s.toolSchemaAenderung()},
		},
		{
			Name:        agentExport,
			Label:       "Export-Berater",
			Description: "Schlägt Exportvorlagen für Excel und CSV vor. Legt Entwürfe an, erzeugt selbst keine Datei.",
			System:      promptExport,
			Trigger:     []string{"Knopf „Vorlage vorschlagen“", "Öffnen der Export-Seite", "nach 10 neuen Dokumenten eines Typs"},
			Tools:       []Tool{s.toolKBSchema(), s.toolKBAuswerten(), s.toolExportVorlagenLesen(), s.toolExportVorlageVorschlagen()},
		},
	}
}
