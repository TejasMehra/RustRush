package main

import (
	"fmt"
	"html/template"
	"math"
	"os"
	"path/filepath"
	"regexp"

	"github.com/TejasMehra/RustRush/internal/rustrush"
)

type shareSafeAssessment struct {
	Language, Function, Generation, Correctness, Recommendation  string
	OriginalTime, RustTime, OriginalVariability, RustVariability string
	Ratio, TimingMethod                                          string
	Cases, RepresentativeCases, GeneratedCases                   int
}

var shareSafeAssessmentTemplate = template.Must(template.New("assessment").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>RustRush assessment</title><style>
body{background:#101010;color:#ece9e6;font:16px/1.6 system-ui,sans-serif;max-width:860px;margin:0 auto;padding:2rem}
h1,h2{color:#fff}h1{font-size:2rem}a{color:#ff994b}.card{background:#1b1b1b;border:1px solid #38312d;border-radius:12px;padding:1.2rem;margin:1rem 0}
table{width:100%;border-collapse:collapse}th,td{text-align:left;padding:.6rem;border-bottom:1px solid #393330}th{color:#ffad70}
code{color:#ffad70}small{color:#bcb3ac}strong{color:#fff}
</style></head><body>
<small>RUSTRUSH · EXPERIMENTAL ASSESSMENT</small><h1>Know before you rewrite.</h1>
<div class="card"><strong>{{.Language}}</strong> · Function <code>{{.Function}}</code> · Generation: {{.Generation}}
<p>Correctness: <strong>{{.Correctness}}</strong> ({{.Cases}} cases passed; {{.RepresentativeCases}} user-provided and {{.GeneratedCases}} generated cases).</p>
<p>Recommendation: <strong>{{.Recommendation}}</strong></p></div>
<div class="card"><h2>Observed component timings</h2><table><thead><tr><th>Implementation</th><th>Median</th><th>Variability</th></tr></thead>
<tbody><tr><td>Original</td><td>{{.OriginalTime}}</td><td>{{.OriginalVariability}}</td></tr>
<tr><td>Generated Rust</td><td>{{.RustTime}}</td><td>{{.RustVariability}}</td></tr></tbody></table>
<p>{{.Ratio}}</p><small>{{.TimingMethod}} Variability is the coefficient of variation across paired trials.</small></div>
<div class="card"><h2>Method and limitations</h2><p>RustRush compares the original function and generated candidate in isolated Docker containers. Matching cases do not prove equivalence. Timings are local component measurements, not production latency or an application-level speedup. Short or noisy trials are inconclusive. AI-generated candidates may have additional assumptions; inspect the private assessment report before acting.</p>
<p>This share-safe summary omits paths, source, input values, provider configuration, diagnostics and free-form model output. It includes the function name; review it before sharing.</p></div>
<div class="card"><h2>Repeat</h2><p>From your project run <code>rustrush assess .</code>, select a reviewed function and representative input, and consent to execution. AI generation requires separate provider configuration and source-transmission consent.</p></div>
</body></html>`))

var shareSafeFunctionName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,255}$`)

func writeShareSafeAssessmentHTML(directory string, report rustrush.AssessmentReport) error {
	view := shareSafeAssessment{
		Language: "Unknown", Function: "Not selected", Generation: "Not generated",
		Correctness: "NOT_RUN", Recommendation: "Inconclusive",
		OriginalTime: "Unavailable", RustTime: "Unavailable",
		OriginalVariability: "Unavailable", RustVariability: "Unavailable",
		Ratio:        "No valid timing comparison is available.",
		TimingMethod: "Measurement method is unavailable.",
	}
	switch report.Language {
	case "python", "go", "javascript", "typescript":
		view.Language = report.Language
	}
	if report.Target != nil && shareSafeFunctionName.MatchString(report.Target.Function) {
		view.Function = report.Target.Function
	}
	if report.GenerationMethod == "deterministic" || report.GenerationMethod == "ai-assisted" {
		view.Generation = report.GenerationMethod
	}
	switch report.Correctness {
	case "PASSED", "FAILED", "INCOMPLETE", "NOT_RUN":
		view.Correctness = report.Correctness
	}
	view.Cases, view.RepresentativeCases, view.GeneratedCases = report.Cases, report.RepresentativeCases, report.GeneratedCases
	if report.Correctness == "PASSED" {
		switch report.Verdict {
		case rustrush.VerdictPort:
			view.Recommendation = "Worth investigating this function"
		case rustrush.VerdictDontPort:
			view.Recommendation = "No improvement demonstrated"
		case rustrush.VerdictOptimizeFirst:
			view.Recommendation = "Optimize the existing implementation first"
		}
	}
	switch report.Language {
	case "python", "go":
		view.TimingMethod = "Batch timings include process startup and input handling."
	case "javascript", "typescript":
		view.TimingMethod = "Batch timings exclude process startup and warm-up."
	}
	var original, rust uint64
	for _, measurement := range report.Measurements {
		if measurement.Status != "measured" || measurement.MedianNS == 0 || measurement.CoefficientOfVariation < 0 ||
			math.IsNaN(measurement.CoefficientOfVariation) || math.IsInf(measurement.CoefficientOfVariation, 0) {
			continue
		}
		timing := fmt.Sprintf("%.3f ms", float64(measurement.MedianNS)/1e6)
		variability := fmt.Sprintf("%.1f%%", measurement.CoefficientOfVariation*100)
		switch measurement.Name {
		case "Baseline":
			original, view.OriginalTime, view.OriginalVariability = measurement.MedianNS, timing, variability
		case "Rust candidate":
			rust, view.RustTime, view.RustVariability = measurement.MedianNS, timing, variability
		}
	}
	if report.PreExtractedFields {
		view.TimingMethod = "Record batches exclude startup, parsing and warm-up. Result checks and output encoding are timed."
		view.Ratio = "Inconclusive. Rust receives pre-extracted fields while the original performs field lookups. These times cannot establish a speedup."
	} else if report.Correctness == "PASSED" && original > 0 && rust > 0 {
		view.Ratio = fmt.Sprintf("Observed original / Rust median ratio: %.2fx.", float64(original)/float64(rust))
		if report.Verdict == rustrush.VerdictInconclusive {
			view.Ratio += " Inconclusive: this is not a validated speedup."
		}
	}
	path := filepath.Join(directory, "assessment.html")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create share-safe assessment HTML: %w", err)
	}
	writeErr := shareSafeAssessmentTemplate.Execute(file, view)
	closeErr := file.Close()
	if writeErr != nil {
		return fmt.Errorf("write share-safe assessment HTML: %w", writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close share-safe assessment HTML: %w", closeErr)
	}
	return nil
}
