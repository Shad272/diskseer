// diskseer — diagnostica dischi che dà un verdetto, non una tabella di numeri.
//
// Copyright (C) 2026 Shad272. This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version. This program is distributed in the hope that it will be
// useful, but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU General
// Public License for more details. You should have received a copy of the
// licence along with this program; if not, see <https://www.gnu.org/licenses/>.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/shad272/diskseer/internal/collect"
	"github.com/shad272/diskseer/internal/elevate"
	"github.com/shad272/diskseer/internal/gui"
	"github.com/shad272/diskseer/internal/i18n"
	"github.com/shad272/diskseer/internal/model"
	"github.com/shad272/diskseer/internal/platform"
	"github.com/shad272/diskseer/internal/report"
	"github.com/shad272/diskseer/internal/rules"
	"github.com/shad272/diskseer/internal/safefile"
	"github.com/shad272/diskseer/internal/settings"
	"github.com/shad272/diskseer/internal/terminal"
	"github.com/shad272/diskseer/internal/tuning"
)

const version = "2.0.0-alpha.2"

// Set by the local release build. Default builds do not claim a Git revision.
var buildRevision = "unrecorded"

// main non fa altro che decidere con quale codice uscire.
//
// Il lavoro sta in esegui(), che restituisce il codice invece di chiamare
// os.Exit da dentro: os.Exit termina il processo all'istante, e un os.Exit
// sparso nel mezzo del programma salterebbe qualunque cosa venga dopo.
func main() {
	child, finish, err := terminal.Receive()
	if err != nil {
		fmt.Fprintln(os.Stderr, "diskseer:", err)
		os.Exit(3)
	}
	terminalChild = child
	code := esegui()
	finish(code)
	os.Exit(code)
}

var terminalChild bool
var activeProfile tuning.Profile

func raccogli() (model.Snapshot, error) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	snap, err := collect.CollectContext(ctx, activeProfile)
	snap.SchemaVersion = model.SnapshotSchema
	return snap, err
}

func esegui() int {
	var (
		terminalFlag = flag.String("terminal", "direct", "where to run: direct (this window, default), auto, wt, pwsh, powershell, cmd")
		direct       = flag.Bool("direct", false, "keep this console; never relaunch")
		profileFlag  = flag.String("profile", "auto", "performance profile: auto, conservative, balanced, fast")
		workersFlag  = flag.Int("workers", 0, "disk workers: 0 adaptive, 1-4 explicit with resource ceilings")
		diagnostics  = flag.Bool("diagnostics", false, "print capability and launch diagnostics as JSON, without reading disks")
		lang         = flag.String("lang", "en", "report language: en or it")
		asJSON       = flag.Bool("json", false, "print raw data as JSON instead of the report")
		findingsJSON = flag.Bool("findings-json", false, "print versioned findings and storage coverage as JSON")
		input        = flag.String("input", "", "diagnose a local snapshot file without reading hardware")
		compare      = flag.String("compare", "", "compare a previous snapshot to --input (requires --same-device N)")
		sameDevice   = flag.String("same-device", "", "confirm the numeric index identifies the same physical device in both snapshots")
		noColor      = flag.Bool("no-color", false, "disable ANSI colours")
		showVersion  = flag.Bool("version", false, "print the version and exit")
		showBuild    = flag.Bool("build-info", false, "print build provenance as JSON and exit")
		htmlPath     = flag.String("html", "", "save the report as an HTML page at the given path")
		technician   = flag.String("technician", "", "name of whoever ran the diagnosis, printed on the report")
		contact      = flag.String("contact", "", "contact details of whoever ran the diagnosis")
		customer     = flag.String("customer", "", "customer name, printed on the report")
		anonymous    = flag.Bool("anonymous", false, "redact identifying fields and timestamps")
		showGUI      = flag.Bool("gui", false, "open the report in the default browser")
		watch        = flag.Bool("watch", false, "keep running and refresh the readings continuously")
		interval     = flag.Duration("interval", 3*time.Second, "how often to refresh in watch mode (minimum 1s)")
		showMenu     = flag.Bool("menu", false, "show the interactive menu instead of printing the report once")
		plain        = flag.Bool("ascii", false, "use plain characters only, for consoles that cannot draw the rest")
		unicode      = flag.Bool("unicode", false, "use the decorated characters even if the console was not recognised")
	)
	flag.Bool("no-elevate", false, "start without requesting administrator privileges (default)")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "diskseer: unexpected positional arguments; see --help")
		return 3
	}

	if *showVersion {
		fmt.Printf("diskseer %s (%s/%s, %s)\n", version, runtime.GOOS, runtime.GOARCH, runtime.Version())
		return 0
	}
	if *showBuild {
		info := map[string]string{"version": version, "os": runtime.GOOS, "arch": runtime.GOARCH, "go": runtime.Version(), "revision": buildRevision}
		if err := json.NewEncoder(os.Stdout).Encode(info); err != nil {
			fmt.Fprintln(os.Stderr, "diskseer:", err)
			return 3
		}
		return 0
	}
	for _, name := range []string{"input", "compare", "same-device", "html", "terminal", "profile"} {
		if scrittoDaRigaDiComando(name) && strings.TrimSpace(flag.Lookup(name).Value.String()) == "" {
			fmt.Fprintf(os.Stderr, "diskseer: --%s requires a value\n", name)
			return 3
		}
	}
	switch *lang {
	case "en", "EN", "en-US", "en-GB", "it", "IT", "it-IT", "ita":
	default:
		fmt.Fprintln(os.Stderr, "diskseer: --lang must be en or it")
		return 3
	}
	if *interval < time.Second || *plain && *unicode || *showMenu && (*watch || *showGUI || *htmlPath != "") ||
		*diagnostics && (*asJSON || *findingsJSON || *showMenu || *watch || *showGUI || *htmlPath != "") ||
		*asJSON && *findingsJSON || (*asJSON || *findingsJSON) && (*watch || *showMenu || *showGUI || *htmlPath != "") ||
		*input != "" && (*watch || *showMenu || *diagnostics) ||
		*compare != "" && (*input == "" || *sameDevice == "" || *findingsJSON || *anonymous || *htmlPath != "" || *showGUI) ||
		*compare == "" && *sameDevice != "" {
		fmt.Fprintln(os.Stderr, "diskseer: incompatible output or snapshot options; see --help")
		return 3
	}
	if *htmlPath != "" {
		if err := validateReportPath(*input, *htmlPath); err != nil {
			fmt.Fprintln(os.Stderr, "diskseer:", err)
			return 3
		}
	}
	machineOutput := *asJSON || *findingsJSON

	ansiOK := report.PrepareConsole()

	// Le preferenze salvate valgono come punto di partenza, le opzioni scritte
	// sulla riga di comando le scavalcano. L'ordine non è arbitrario: chi
	// scrive un'opzione la sta chiedendo adesso, per questa esecuzione, e deve
	// vincere su una scelta fatta settimane fa dentro un menu.
	cfg := settings.Carica()
	caps := platform.Detect()
	normalizeSavedOptions(&cfg, caps)
	if scrittoDaRigaDiComando("terminal") {
		cfg.Terminal = *terminalFlag
	}
	if scrittoDaRigaDiComando("profile") {
		cfg.Profile = *profileFlag
	}
	if scrittoDaRigaDiComando("workers") {
		cfg.Workers = *workersFlag
	}
	var profileErr error
	activeProfile, profileErr = tuning.Select(caps, cfg.Profile, cfg.Workers)
	if profileErr != nil || !terminal.Valid(cfg.Terminal) {
		fmt.Fprintln(os.Stderr, "diskseer: invalid terminal/profile/workers configuration", profileErr)
		return 3
	}
	activeProfile.Apply()
	req := terminal.Request{Preference: cfg.Terminal, Direct: *direct || elevate.Elevato(), Child: terminalChild, NonInteractive: machineOutput || *diagnostics || *input != "", Explicit: scrittoDaRigaDiComando("terminal") && *terminalFlag != "auto"}
	var candidates []terminal.Candidate
	var discoveryLog []string
	// No discovery subprocesses, new windows or log noise for pipes/scripts.
	if *diagnostics || (caps.Console && caps.InputConsole && (caps.OwnConsole || req.Explicit) && !req.Direct && req.Preference != "direct" && !req.Child && !req.NonInteractive && !caps.InTerminal) {
		candidates, discoveryLog = terminal.DiscoverDetailed(caps)
	}
	if *diagnostics {
		kinds := []string{}
		for _, c := range candidates {
			kinds = append(kinds, c.Kind)
		}
		if err := json.NewEncoder(os.Stdout).Encode(struct {
			Capabilities platform.Capabilities
			Profile      tuning.Profile
			Candidates   []string
			Log          []string
		}{caps, activeProfile, kinds, discoveryLog}); err != nil {
			fmt.Fprintln(os.Stderr, "diskseer:", err)
			return 3
		}
		return 0
	}
	candidates, _ = terminal.Select(caps, req, candidates)
	if len(candidates) > 0 {
		for _, entry := range discoveryLog {
			fmt.Fprintln(os.Stderr, "diskseer: terminal:", entry)
		}
		args := append([]string(nil), os.Args[1:]...)
		if caps.OwnConsole && !scrittoDaRigaDiComando("menu") && !*watch && !*showGUI && *htmlPath == "" {
			args = append(args, "--menu")
		}
		if launched, code := terminal.Launch(candidates, args, caps.OwnConsole, func(msg string) { fmt.Fprintln(os.Stderr, "diskseer: terminal:", msg) }); launched {
			return code
		}
	}
	if scrittoDaRigaDiComando("lang") {
		cfg.Language = *lang
	}
	if scrittoDaRigaDiComando("interval") {
		cfg.Interval = interval.String()
	}
	if scrittoDaRigaDiComando("technician") {
		cfg.Technician = *technician
	}
	if scrittoDaRigaDiComando("contact") {
		cfg.Contact = *contact
	}
	if scrittoDaRigaDiComando("customer") {
		cfg.Customer = *customer
	}
	// I colori spenti dalla riga di comando restano fuori dalle impostazioni di
	// proposito: --no-color riguarda questa esecuzione, non è una preferenza da
	// ricordare. Se finisse dentro cfg, basterebbe un --no-color seguito da una
	// qualsiasi modifica dal menu per salvare un diskseer in bianco e nero che
	// nessuno ha chiesto.
	coloriConsentiti := !*noColor && os.Getenv("NO_COLOR") == ""

	l := i18n.Da(cfg.Language)
	if *compare != "" {
		return runComparison(*compare, *input, *sameDevice, *asJSON, l, os.Stdout, os.Stderr)
	}
	colore := ansiOK && coloriConsentiti && cfg.Colors

	// La scelta dei caratteri ha tre livelli, dal più immediato al più lontano:
	// l'opzione scritta adesso, l'impostazione salvata, e in mancanza di
	// entrambe il riconoscimento del terminale. Le opzioni sono due e opposte
	// perché il riconoscimento può sbagliare in due direzioni.
	consolaRicca := report.ConsolaDisegnaSimboli()
	piano := cfg.Piani(consolaRicca)
	if *plain {
		piano = true
	}
	if *unicode {
		piano = false
	}
	uscita := report.Uscita(os.Stdout, piano)

	if !machineOutput {
		fmt.Fprint(uscita, report.Banner(colore))
	}

	// Il menu compare solo quando c'è una persona davanti: con un doppio clic,
	// o quando lo si chiede. Mai in modalità JSON, che serve agli script, e mai
	// insieme a --watch, che è già una schermata interattiva per conto suo.
	modalitaMenu := (*showMenu || (caps.OwnConsole && !scrittoDaRigaDiComando("menu") && !*showGUI && *htmlPath == "")) && !machineOutput && !*watch && *input == ""

	// La rotella gira solo se c'è uno schermo a guardarla. Con l'uscita
	// rediretta su file i ritorni a capo lascerebbero una scia di rotelle
	// sovrapposte dentro il file, e in modalità JSON romperebbero il formato.
	var attesa *report.Attesa
	if ansiOK && !machineOutput && *input == "" {
		attesa = report.Printer{W: uscita, Color: colore, Lang: l}.
			Attendi(l.S("loading", "caricamento"))
	} else if !machineOutput && *input == "" {
		fmt.Fprintln(uscita, l.S("Reading inventory and drive counters. Ctrl+C cancels.", "Lettura inventario e contatori dei dischi. Ctrl+C annulla."))
	}

	var snap model.Snapshot
	var err error
	if *input != "" {
		snap, err = readSnapshot(*input)
		if !machineOutput {
			fmt.Fprintln(uscita, l.S("Diagnosing an imported snapshot.", "Diagnosi di uno snapshot importato."))
		}
	} else {
		snap, err = raccogli()
	}
	attesa.Ferma()

	if err != nil && !modalitaMenu {
		fmt.Fprintln(os.Stderr, "diskseer: data collection failed:", err)
		return 3
	}
	snap.SchemaVersion = model.SnapshotSchema

	view := snapshotForOutput(snap, *anonymous)

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(view); err != nil {
			fmt.Fprintln(os.Stderr, "diskseer:", err)
			return 3
		}
		return 0
	}

	findings := rules.Run(view, l)
	if *findingsJSON {
		if err := writeFindingsJSON(os.Stdout, view, findings); err != nil {
			fmt.Fprintln(os.Stderr, "diskseer:", err)
			return 3
		}
		return codiceEsito(findings)
	}
	stampante := report.Printer{W: uscita, Color: colore, Lang: l}

	// Modalità interattiva: si mostra la diagnosi e poi si lascia decidere.
	//
	// Nessun file viene scritto da solo. Prima il referto HTML compariva
	// accanto all'eseguibile a ogni doppio clic, e la cartella si riempiva di
	// pagine che nessuno aveva chiesto; adesso lo si chiede dal menu.
	if modalitaMenu {
		if err != nil {
			fmt.Fprintln(os.Stderr, "diskseer: data collection failed:", err)
		} else {
			stampante.Print(view, findings)
		}
		return eseguiMenu(&sessione{
			snap:             snap,
			findings:         findings,
			cfg:              cfg,
			lingua:           l,
			anonima:          *anonymous,
			ansi:             ansiOK,
			coloriConsentiti: coloriConsentiti,
			consolaRicca:     consolaRicca,
			pianoDaFlag:      *plain,
			riccoDaFlag:      *unicode,

			// Il flusso grezzo, non quello già confezionato: dal menu si può
			// cambiare l'impostazione dei caratteri, e la scelta deve valere
			// subito invece che al riavvio successivo.
			grezzo:         os.Stdout,
			in:             bufio.NewReader(os.Stdin),
			erroreRaccolta: err,
		})
	}

	opts := report.HTMLOptions{
		Technician: cfg.Technician,
		Contact:    cfg.Contact,
		Customer:   cfg.Customer,
		Version:    version,
		Imported:   *input != "",
	}
	if *anonymous || snap.Redacted {
		opts.Technician, opts.Contact, opts.Customer = "", "", ""
	}

	percorsoHTML := *htmlPath
	erroreOutput := false
	if percorsoHTML == "" && *showGUI {
		percorsoHTML = (&sessione{cfg: cfg}).percorsoAccanto(nomeReferto(view.Redacted))
	}
	if percorsoHTML != "" {
		if err := report.WriteHTMLLang(percorsoHTML, l, view, findings, opts); err != nil {
			// Un referto non salvato non deve far perdere la diagnosi appena
			// fatta: si segnala e si continua a stamparla a schermo.
			fmt.Fprintln(os.Stderr, "diskseer: HTML report not saved:", err)
			percorsoHTML = ""
			erroreOutput = true
		}
	}

	// In modalità dal vivo il ciclo prende il posto di tutto il resto: stampa
	// lui, riscrive lui il referto, e finisce solo quando l'utente lo ferma.
	if *watch {
		if *showGUI && percorsoHTML != "" {
			erroreOutput = !apriNelBrowser(percorsoHTML)
		}
		codice := ciclaDalVivo(stampante, &snap, ansiOK, cfg.Durata(), percorsoHTML, opts, *anonymous)
		if erroreOutput {
			return 3
		}
		return codice
	}

	stampante.Print(view, findings)

	if percorsoHTML != "" {
		fmt.Fprintf(uscita, "  %s %s\n\n", l.S("Report saved to:", "Referto salvato in:"), percorsoHTML)
		if *showGUI {
			erroreOutput = !apriNelBrowser(percorsoHTML)
		}
	}

	// Codice di uscita utilizzabile negli script: permette di far girare
	// diskseer su più macchine e raccogliere solo quelle che hanno problemi.
	if erroreOutput {
		return 3
	}
	return codiceEsito(findings)
}

// scrittoDaRigaDiComando distingue un'opzione scritta davvero dall'utente dal
// suo valore predefinito.
//
// Senza questa distinzione non si potrebbe avere una lingua predefinita nelle
// impostazioni: il valore di --lang è "en" anche quando nessuno l'ha scritto,
// e cancellerebbe a ogni avvio la scelta salvata dal menu.
func scrittoDaRigaDiComando(nome string) bool {
	trovato := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == nome {
			trovato = true
		}
	})
	return trovato
}

func normalizeSavedOptions(cfg *settings.Config, caps platform.Capabilities) {
	if !terminal.Valid(cfg.Terminal) || cfg.Terminal == "" {
		cfg.Terminal = settings.TerminaleQuestaFinestra
	}
	if _, err := tuning.Select(caps, cfg.Profile, cfg.Workers); err != nil {
		cfg.Profile, cfg.Workers = "auto", 0
	}
}

func validateReportPath(input, output string) error {
	dst, err := safefile.LocalPath(output)
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(dst), ".html") {
		return fmt.Errorf("choose a local .html file for the dashboard")
	}
	if input != "" {
		src, err := safefile.LocalPath(input)
		if err != nil {
			return err
		}
		a, _ := os.Stat(src)
		b, _ := os.Stat(dst)
		if strings.EqualFold(src, dst) || (a != nil && b != nil && os.SameFile(a, b)) {
			return fmt.Errorf("the report would overwrite its input snapshot")
		}
	}
	return nil
}

func apriNelBrowser(percorso string) bool {
	if err := gui.Open(percorso); err != nil {
		fmt.Fprintln(os.Stderr, "diskseer: GUI not opened:", err)
		return false
	}
	return true
}

func codiceEsito(findings []rules.Finding) int {
	switch rules.Overall(findings) {
	case rules.SevCritical:
		return 2
	case rules.SevWarn:
		return 1
	}
	return 0
}

// nomeReferto distingue anche diagnosi consecutive nello stesso minuto.
func nomeReferto(redacted bool) string {
	if redacted {
		return redactedFilename("diskseer-report-", ".html")
	}
	return "diskseer-report-" + time.Now().Format("2006-01-02-150405.000000000") + ".html"
}

// Redacted exports omit precise timestamps even in their generated names.
func redactedFilename(prefix, extension string) string {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return prefix + "redacted" + extension
	}
	return fmt.Sprintf("%s%x%s", prefix, token, extension)
}

// ciclaDalVivo tiene il programma acceso e ridisegna lo stato a intervalli.
//
// L'inventario della macchina si raccoglie una volta sola: marca, modello e
// capacità dei dischi non cambiano mentre il programma è in esecuzione, e
// rifarli costerebbe tre secondi a giro contro i tre millisecondi che serve
// per rileggere temperature, contatori e spazio libero.
//
// Lo snapshot arriva per puntatore perché il ciclo lo aggiorna sul posto: chi
// esce dalla vista dal vivo — il menu, per esempio — si ritrova in mano i
// valori attuali e non quelli con cui era entrato.
//
// Se è stato chiesto anche il referto HTML, viene riscritto a ogni giro: la
// pagina si ricarica da sola e mostra gli stessi valori del terminale. È il
// motivo per cui non serve un server locale — il file su disco è già il canale
// di comunicazione fra i due.
func ciclaDalVivo(stampante report.Printer, snap *model.Snapshot, ridisegna bool,
	intervallo time.Duration, percorsoHTML string, opts report.HTMLOptions, redacted bool) int {

	l := stampante.Lang
	ripristina := report.PrepareLive(stampante.W, ridisegna)
	defer ripristina()

	// Senza modifica rapida un clic nella finestra non ferma più l'aggiornamento
	// e il primo Ctrl+C arriva sempre al programma. Si rimette com'era uscendo.
	riattivaModificaRapida := report.SospendiModificaRapida()
	defer riattivaModificaRapida()

	// Ctrl+C non deve limitarsi a terminare il processo: il cursore è stato
	// nascosto, e un terminale che resta senza cursore sembra bloccato anche
	// dopo che il programma è finito.
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	ticchettio := time.NewTicker(intervallo)
	defer ticchettio.Stop()

	if ridisegna {
		fmt.Fprint(stampante.W, "\033[2J") // una pulizia sola all'avvio, poi si ridisegna sul posto
	}

	for {
		view := snapshotForOutput(*snap, redacted)
		findings := rules.Run(view, l)
		stampante.PrintLive(view, findings, report.LiveOptions{
			Intervallo: intervallo,
			Elevato:    snap.Elevated,
			Ridisegna:  ridisegna,
		})

		if percorsoHTML != "" {
			// Un referto non scritto non deve fermare il ciclo: la vista a
			// terminale continua a funzionare, ed è quella che si sta guardando.
			if err := report.WriteHTMLLive(percorsoHTML, l, view, findings, opts, intervallo); err != nil {
				fmt.Fprintln(stampante.W, l.S("HTML report not updated:", "Referto HTML non aggiornato:"), err)
			}
		}

		select {
		case <-ctx.Done():
			ripristina()
			fmt.Fprintln(stampante.W)
			// L'ultima pagina rimane consultabile senza ricaricarsi per sempre.
			if percorsoHTML != "" {
				if err := report.WriteHTMLLang(percorsoHTML, l, view, findings, opts); err != nil {
					fmt.Fprintln(stampante.W, l.S("HTML report not saved:", "Referto HTML non salvato:"), err)
					return 3
				}
			}
			return codiceEsito(findings)
		case <-ticchettio.C:
			if err := collect.RefreshContext(ctx, snap, activeProfile); err == nil && ctx.Err() == nil {
				snap.Time = time.Now()
			}
		}
	}
}
