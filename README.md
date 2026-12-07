# IKS AKOP — accreditation assistant for programme guarantors

A local Windows application that helps a university programme guarantor prepare the self-assessment report (SAR) for national accreditation (NAQA, Ukraine). Go standard-library backend on `127.0.0.1` with an embedded React/TypeScript UI, opened in an Edge app window. No cloud service is required; all data stays on the user's PC.

**Language:** the interface is available in Ukrainian (default) and English (switch in the sidebar). Ukrainian documentation: [README.uk.md](README.uk.md).

## What it does
- Fill in the SAR form field by field with character counters, version history and six field states.
- Role-based workflow (guarantor, executor, auditor, manager, quality coordinator, admin, external expert) with case state transitions and a four-step approval route.
- Evidence management: files and links, fact cards, institutional document library with versioning, link checker.
- Internal audit: remarks, verification, criterion scores; expert panel request register and remediation plan.
- Programme-outcome (PLO) matrix and syllabus analysis: rules without a model plus an optional LLM review with quote verification.
- Exchange of work between computers through `.akop` files (merge with conflict detection), export package (XLSX, ZIP, DOCX).
- Optional LLM assistance: local models (Jan, Ollama, LM Studio, llama.cpp) and/or OpenAI cloud, selectable per installation.

## Build
Requires Go 1.24+ (Node 20+ only to change the UI).
```
go test ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-s -w" -o akop.exe ./cmd/akop
cd web && npm install && npm run build   # refreshes internal/ui/dist
```
The built UI is committed in `internal/ui/dist`, so a plain `go build` is enough.

## Chat with the model in a field (v20)
The field editor has a **"Chat with the model"** panel. Each request automatically includes the NAQA guidance for the field and, as you choose, the current field text, the field's evidence and programme files (passages relevant to the latest question are picked; the answer shows which documents were used). There are quick questions, "Append to text" / "Replace text" / "Insert into field" buttons (inserted text stays marked "unverified") and "Copy". Chat rules: invent nothing, mark gaps as `[потрібно: …]`, never assign levels A–F. Conversations are stored per field in the data folder's `chats/`, only on this computer, and **never go into the `.akop` file**; you can clear them there. Chat is a separate hybrid-mode task (it can be pinned "Local only" or to the cloud). An executor sees the chat only for assigned fields; an expert has no chat. API: `POST /api/ai/chat {code, message, useText, from}`, `GET|DELETE /api/chat/{code}`.

## Fill a sub-criterion from evidence (v19)
Besides "Fill from programme files" (files from the "Programme sources" tab), a field has a **"Fill from evidence"** button: the model drafts the text from the evidence files attached to that very field (the "Evidence and facts" block). DOCX, TXT, CSV and PDF with a text layer are read (PDF text is extracted by the browser and cached). Evidence of other fields and links are not used; if there is none or the format is unreadable, the app says what to add. The model names the source document in the draft, and "Where it comes from" lists the evidence titles. As before, the draft stays unverified until the guarantor confirms it. API: `POST /api/ai/draft {code, from: "sources"|"evidence"}`.

## Hybrid AI use (v18)
The local and the cloud model can work at the same time (Settings → Hybrid mode):
- **Per-task routing.** For text review, answer outline, draft from programme files, syllabus analysis and fact check separately: "as chosen above" / "Local only" / "OpenAI cloud". "Local only" is strict: the text of that task never goes to the cloud under any circumstances, not even as a fallback.
- **Second opinion.** The "Second opinion (local + cloud)" button in a field sends the same text to both models in parallel and shows the answers side by side, with a summary of verdict agreement and major-drawback codes (common / local only / cloud only). If one model fails, the other is still shown. Both profiles must be ready (cloud: key, model, consent).
- **Fallback.** If the main model fails, the request is repeated on the other one. The answer is labelled, and the journal records where it was processed.
- Pinning to the cloud and the second opinion need the same consent to send texts to OpenAI. API: `PUT /api/settings/hybrid`, `POST /api/ai/review2`.

## NAQA guidance and prompts (v17)
For each of the 82 form fields the app knows what NAQA experts check (per the NAQA clarifications), which evidence is needed, which major drawbacks from the 2026 list are possible, and what does not count as good practice. It is shown in the Fill tab ("NAQA guidance for this field", works without any model) and built into every model request: text review (with a "Possible signs of major drawbacks" block, restricted to codes valid for that field), answer outline, and draft from programme documents. "Copy: ..." buttons build the same prompt for any external chat. Details and update procedure: `docs/PROMPTS.md` (Ukrainian).

## Status
Working prototype used for a real accreditation case (Computer Science, Taras Shevchenko National University of Kyiv). The form reference (`internal/framework/form2024.csv`) is based on a draft form and should be checked against the official one. Server-side messages and form field titles are in Ukrainian only.
