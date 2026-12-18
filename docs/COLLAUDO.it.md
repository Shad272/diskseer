# Collaudo di Diskseer 2.0.0-alpha.2

Avvia il collaudo come utente normale. Il programma legge le informazioni esposte da Windows e dal firmware. Non esegue riparazioni, test di superficie o modifiche ai parametri del disco. Le operazioni di salvataggio scrivono referti e impostazioni sul volume scelto.

## Primo avvio

1. Estrai lo ZIP in una cartella locale scrivibile su un volume affidabile. Verifica gli hash con `Get-FileHash .\diskseer*.exe -Algorithm SHA256` e confrontali con `SHA256SUMS.txt`. Gli eseguibili sono privi di firma digitale.
2. Avvia `diskseer.exe` con un doppio clic e scegli la dashboard nel menu. Da PowerShell puoi richiedere direttamente l’italiano con il comando seguente.

```powershell
.\diskseer.exe --direct --no-elevate --lang it --gui --html .\collaudo.html
```

3. Leggi il risultato e la copertura. Una richiesta di riparazione riguarda il filesystem del volume indicato. Da sola non identifica un guasto fisico. Se Windows chiede una riparazione, copia prima i dati importanti su un altro dispositivo e verifica la copia. Controlla l’identità del volume e lo stato attuale in Windows prima di intervenire.
4. Se l’accesso al firmware viene negato, restano disponibili i dati ottenuti da Windows. Il menu offre un riavvio esplicito come amministratore. Il collaudo di base non lo richiede.

## Prove ripetibili

| Prova | Risultato atteso |
| --- | --- |
| ` .\diskseer.exe --lang it --input .\testdata\alpha-demo.json --gui` | Dati sintetici, tre dispositivi, uno privo di lettura diretta, una criticità. Codice di uscita 2 previsto. |
| Filtra per gravità, cerca un termine e segui un’azione | Il collegamento mostra il dispositivo o volume corretto e rende visibile il dettaglio. |
| Apri l’anteprima di stampa con un filtro attivo | Tutte le segnalazioni e le evidenze sono incluse. Alla chiusura torna il filtro. |
| ` .\diskseer.exe --direct --lang it --watch --gui --interval 5s` | Verifica pausa, ripresa e apertura dei dettagli. Usa Ctrl+C nel terminale per terminare. Il referto finale rimane leggibile. |
| ` .\diskseer.exe --direct --anonymous --json` | Orari precisi e identificativi rimossi. Capacità, lettere e contatori rimangono riconoscibili. |
| ` .\diskseer.exe --build-info` | Versione, sistema, architettura, Go e revisione. |

Il monitoraggio aggiorna contatori diretti e spazio disponibile. La salute del filesystem viene rilevata all’avvio. Dopo un cambio di unità o un intervento, ripeti la scansione completa. Un contatore storico richiede un confronto nel tempo. Vedi la [guida CLI](CLI.md).

## Segnalare problemi

Indica versione, architettura, sistema operativo, passaggi e risultato atteso. Preferisci il campione sintetico. Tieni privati referti, lettere associate a dati personali, modelli, percorsi, nominativi e snapshot reali. Elimina i file di prova quando hai finito.
