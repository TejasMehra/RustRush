import { useState } from "react";

const repo = "https://github.com/TejasMehra/RustRush";
const docs = `${repo}/blob/main/`;
const base = import.meta.env.BASE_URL;

const sections = [
  { number: "01", label: "Method", href: "#method" },
  { number: "02", label: "Languages", href: "#languages" },
  { number: "03", label: "Evidence", href: "#evidence" },
  { number: "04", label: "Start", href: "#try" },
];

const methodSteps = [
  {
    number: "01",
    title: "Choose one operation",
    body: "Choose an executable workload or an HTTP endpoint in a Go, Python, or Node.js service. The guide is not production profiling.",
  },
  {
    number: "02",
    title: "Generate or provide a candidate",
    body: "Development assessment generates Rust for narrow supported functions. Manual and HTTP comparisons still require your own equivalent candidate.",
  },
  {
    number: "03",
    title: "Match the output",
    body: "Both implementations receive the same input. HTTP status, configured headers and response bodies are checked before and during trials.",
  },
  {
    number: "04",
    title: "Read the measurements",
    body: "Warm-ups precede alternating paired trials. HTTP reports show throughput, request latency, errors, resource samples and reliability warnings.",
  },
];

function App() {
  const [menuOpen, setMenuOpen] = useState(false);

  const closeMenu = () => setMenuOpen(false);

  return (
    <>
      <a className="skip-link" href="#main">Skip to content</a>

      <header className="site-header">
        <div className="header-inner">
          <a className="brand" href="#top" aria-label="RustRush home" onClick={closeMenu}>
            <img src={`${base}rustrush-logo-transparent.png`} alt="" />
            <span>RustRush</span>
          </a>
          <span className="header-note">Know before you rewrite</span>
          <button
            className="menu-toggle"
            type="button"
            aria-expanded={menuOpen}
            aria-controls="primary-navigation"
            onClick={() => setMenuOpen((open) => !open)}
          >
            <span>{menuOpen ? "Close" : "Menu"}</span>
            <span className="menu-glyph" aria-hidden="true">{menuOpen ? "−" : "+"}</span>
          </button>
          <nav
            className={`primary-nav${menuOpen ? " is-open" : ""}`}
            id="primary-navigation"
            aria-label="Main navigation"
          >
            <a href="#method" onClick={closeMenu}>Method</a>
            <a href="#languages" onClick={closeMenu}>Languages</a>
            <a href="#evidence" onClick={closeMenu}>Reading a report</a>
            <a href="#try" onClick={closeMenu}>Try the demo</a>
            <a className="github-link" href={repo} target="_blank" rel="noreferrer" onClick={closeMenu}>
              GitHub <span aria-hidden="true">↗</span>
            </a>
          </nav>
        </div>
      </header>

      <main id="main">
        <div className="page-frame" id="top">
          <aside className="index-rail" aria-label="Page sections">
            <span className="rail-caption">FIELD<br />NOTES / 01</span>
            <nav aria-label="Section index">
              {sections.map((section) => (
                <a key={section.number} href={section.href}>
                  <span>{section.number}</span>
                  <span>{section.label}</span>
                </a>
              ))}
            </nav>
            <span className="rail-end">R/R</span>
          </aside>

          <div className="page-content">
            <section className="hero" aria-labelledby="hero-title">
              <div className="hero-copy">
                <p className="folio"><span>RUSHRUSH</span><span>BENCHMARK NOTES&nbsp; / &nbsp;001</span></p>
                <p className="hero-index">THE REWRITE QUESTION</p>
                <h1 id="hero-title">Know before you <em>rewrite.</em></h1>
                <p className="hero-lede">
                  Automatically generate and benchmark Rust alternatives for supported Python, Go and JavaScript functions.
                  No handwritten Rust is needed for those narrow workloads. The feature is in development main,
                  not the published v0.1.0-alpha.1; it does not translate an application.
                </p>
                <div className="hero-actions">
                  <a className="action-link" href="#try">
                    <span>Run the local demo</span><span aria-hidden="true">↓</span>
                  </a>
                  <span className="action-note">Go · Python · Node.js · no API key</span>
                </div>
                <div className="hero-fact">
                  <span className="fact-rule" />
                  <p>A microbenchmark can inform one decision. It cannot predict an entire production system.</p>
                </div>
              </div>

              <figure className="comparison-sheet" aria-labelledby="sheet-title">
                <div className="sheet-top">
                  <span id="sheet-title">REPORT PREVIEW <span className="sheet-slash">/</span> SCHEMA 1.1</span>
                  <span className="sample-stamp">NO RUN ATTACHED</span>
                </div>
                <div className="sheet-title-row">
                  <div>
                    <p className="sheet-overline">ONE OPERATION · TWO IMPLEMENTATIONS</p>
                    <h2>Compare the work,<br />not the promise.</h2>
                  </div>
                  <div className="verdict">
                    <span>VERDICT</span>
                    <strong>INCONCLUSIVE</strong>
                  </div>
                </div>

                <div className="protocol-visual">
                  <div className="protocol-heading">
                    <span>COMPARISON SEQUENCE</span>
                    <span>ILLUSTRATION · NOT TO SCALE</span>
                  </div>
                  <svg viewBox="0 0 620 174" role="img" aria-labelledby="protocol-title protocol-desc">
                    <title id="protocol-title">Go, Python or Node.js baseline and Rust benchmark protocol</title>
                    <desc id="protocol-desc">
                      A schematic of both implementations receiving the same input,
                      passing through an output check, then entering timing. The
                      diagram contains no measured durations.
                    </desc>
                    <text className="svg-head" x="170" y="24">SAME INPUT</text>
                    <text className="svg-head" x="355" y="24">OUTPUT CHECK</text>
                    <text className="svg-head" x="520" y="24">TIMING</text>
                    <text className="svg-lane" x="4" y="72">BASELINE</text>
                    <text className="svg-sublane" x="4" y="88">baseline</text>
                    <text className="svg-lane" x="4" y="133">RUST</text>
                    <text className="svg-sublane" x="4" y="149">candidate</text>
                    <path className="svg-track" d="M92 76H557 M92 137H557" />
                    <path className="svg-shared" d="M170 76V137 M355 76V137 M520 76V137" />
                    <circle className="svg-node" cx="170" cy="76" r="5" />
                    <circle className="svg-node" cx="170" cy="137" r="5" />
                    <circle className="svg-gate" cx="355" cy="76" r="7" />
                    <circle className="svg-gate" cx="355" cy="137" r="7" />
                    <path className="svg-gate-link" d="M355 83V130" />
                    <path className="svg-clock" d="M512 76h16m-16 61h16" />
                    <path className="svg-tick" d="M543 65v22m14-22v22m-14 39v22m14-22v22" />
                    <text className="svg-foot" x="92" y="168">OUTPUTS MUST MATCH BEFORE MEASURED TRIALS</text>
                  </svg>
                </div>

                <div className="sheet-check">
                  <span className="check-mark" aria-hidden="true">!</span>
                  <span>Correctness gate</span>
                  <strong>NOT RUN</strong>
                </div>
                <table className="sheet-measurements" aria-label="Report measurement fields, unavailable because no benchmark is attached">
                  <thead>
                    <tr><th scope="col">PROCESS MEASUREMENT</th><th scope="col">BASELINE</th><th scope="col">RUST</th></tr>
                  </thead>
                  <tbody>
                    <tr><th scope="row">p50 / p95 / p99</th><td>n/a</td><td>n/a</td></tr>
                    <tr><th scope="row">Throughput</th><td>n/a</td><td>n/a</td></tr>
                    <tr><th scope="row">Timing mode</th><td>not recorded</td><td>not recorded</td></tr>
                  </tbody>
                </table>
                <figcaption className="sheet-caption">
                  <span>Illustrative interface.</span>
                  <span>No benchmark was run.</span>
                </figcaption>
              </figure>
            </section>

            <section className="method-section ruled-section" id="method" aria-labelledby="method-title">
              <div className="section-marker"><span>01</span><span>METHOD</span></div>
              <div className="method-layout">
                <div className="section-intro">
                  <p className="section-kicker">A small experiment, end to end</p>
                  <h2 id="method-title">Keep the question <em>narrow.</em></h2>
                  <p>Assess a supported function automatically, or compare your own candidate for a focused operation or HTTP service in Docker.</p>
                </div>
                <ol className="method-list">
                  {methodSteps.map((step) => (
                    <li key={step.number}>
                      <span className="step-number">{step.number}</span>
                      <div>
                        <h3>{step.title}</h3>
                        <p>{step.body}</p>
                      </div>
                      <span className="step-mark" aria-hidden="true">↗</span>
                    </li>
                  ))}
                </ol>
              </div>
            </section>

            <section className="languages-section ruled-section" id="languages" aria-labelledby="languages-title">
              <div className="section-marker"><span>02</span><span>LANGUAGES</span></div>
              <div className="evidence-layout">
                <div className="section-intro">
                  <p className="section-kicker">One engine, three baselines</p>
                  <h2 id="languages-title">Go, Python and Node.js, <em>one gate.</em></h2>
                  <p>Go, Python and Node.js executable workloads and HTTP services can be compared with equivalent Rust candidates using correctness-gated paired trials.</p>
                </div>
                <div className="evidence-ledger">
                  <div className="ledger-head">
                    <span>BASELINE</span>
                    <span>CONTRACT AND LIMITS</span>
                  </div>
                  <div className="ledger-row">
                    <span className="ledger-type lang">GO</span>
                    <p>Use a Go workload or HTTP service. The local Docker comparison builds offline in restricted containers.</p>
                  </div>
                  <div className="ledger-row">
                    <span className="ledger-type lang">PYTHON</span>
                    <p>Use a Python workload or HTTP service. Docker comparisons require a local <code>python:3</code> image.</p>
                  </div>
                  <div className="ledger-row">
                    <span className="ledger-type lang">NODE.JS</span>
                    <p>Use a Node.js workload or HTTP service. Docker comparisons require a local <code>node:22</code> image.</p>
                  </div>
                  <p className="ledger-foot">The legacy <code>candidate</code> command has narrower language and container support. HTTP comparisons require a local Docker daemon and preinstalled images.</p>
                </div>
              </div>
            </section>

            <section className="evidence-section ruled-section" id="evidence" aria-labelledby="evidence-title">
              <div className="section-marker"><span>03</span><span>EVIDENCE</span></div>
              <div className="evidence-layout">
                <div className="section-intro">
                  <p className="section-kicker">A report is not a forecast</p>
                  <h2 id="evidence-title">Separate what ran from what was <em>assumed.</em></h2>
                  <p>JSON keeps the raw samples. Markdown explains the result. SVG gives you a compact summary.</p>
                  <a className="inline-link" href={`${docs}docs/report-schema.md`}>Read the report schema <span aria-hidden="true">↗</span></a>
                </div>
                <div className="evidence-ledger">
                  <div className="ledger-head">
                    <span>IN A RUSHRUSH REPORT</span>
                    <span>HOW TO READ IT</span>
                  </div>
                  <div className="ledger-row">
                    <span className="ledger-type measured">MEASURED</span>
                    <p>HTTP reports include request throughput, p50/p95/p99 latency, errors, and sampled service CPU and memory when available. Executable workload timing includes process startup by default.</p>
                  </div>
                  <div className="ledger-row">
                    <span className="ledger-type modeled">MODELED</span>
                    <p>ROI arithmetic from your workload, CPU, cost, and effort assumptions. It is not a forecast.</p>
                  </div>
                  <div className="ledger-row inconclusive-row">
                    <span className="ledger-type inconclusive">INCONCLUSIVE</span>
                    <p>Missing, failed, timed-out, mismatched, noisy, or low-resolution evidence. Rust is not assumed to be faster; a noisy run gives no speedup verdict.</p>
                  </div>
                  <div className="ledger-row">
                    <span className="ledger-type measured">HTTP EXAMPLE</span>
                    <p>On macOS ARM64 with Docker, a synthetic Go/Rust endpoint at concurrency 1 returned matching responses and no errors. With one CPU per service, two for the generator, and three three-second paired trials, median throughput was 22,416/30,479 requests/s and p95 was 0.10/0.06 ms. The result was inconclusive because throughput varied; it does not demonstrate a speedup.</p>
                  </div>
                  <p className="ledger-foot">No confidence intervals are computed. A matching checksum is not proof of full semantic equivalence.</p>
                </div>
              </div>
            </section>

            <aside className="principle" aria-label="RustRush's measurement principle">
              <span className="principle-index">A PRACTICAL LIMIT</span>
              <p>A benchmark can tell you what happened in one test. <em>It cannot tell you what your whole backend needs.</em></p>
            </aside>

            <section className="start-section ruled-section" id="try" aria-labelledby="start-title">
              <div className="section-marker"><span>04</span><span>START HERE</span></div>
              <div className="start-layout">
                <div className="section-intro">
                  <p className="section-kicker">Run it on your machine</p>
                  <h2 id="start-title">Start with the <em>demo.</em></h2>
                  <p>The public experimental alpha is available now. Select v0.1.0-alpha.1 explicitly: GitHub's latest-stable endpoint excludes prereleases. The HTTP demo requires Docker, local images and explicit execution consent.</p>
                  <p>Run <code>rustrush analyze</code> and <code>rustrush guide</code> in your backend to explore static hypotheses; profiling and an equivalent Rust implementation are still necessary. New development features on main are not included in the published alpha.</p>
                  <p>Development main includes a standalone automatic assessment demo; the planned v0.2.0-alpha.1 is not published yet. It requires Docker and local images, explicit consent, and supports narrow function subsets only.</p>
                  <pre><code>go install github.com/TejasMehra/RustRush/cmd/rustrush@main{"\n"}docker pull rust:1{"\n"}docker pull golang:1.24{"\n"}docker pull python:3{"\n"}rustrush assess demo --language python --allow-execute</code></pre>
                  <a className="inline-link" href={`${repo}/releases/tag/v0.1.0-alpha.1`}>Download the alpha <span aria-hidden="true">↗</span></a>
                  <a className="inline-link" href={`${docs}docs/benchmark-methodology.md`}>Benchmark methodology <span aria-hidden="true">↗</span></a>
                </div>
                <div className="command-block">
                  <div className="command-heading">
                    <span>MACOS / LINUX TERMINAL</span>
                    <span>NO API KEY</span>
                  </div>
                  <pre><code><span className="prompt">$</span> curl -fsSL https://raw.githubusercontent.com/TejasMehra/RustRush/main/scripts/install.sh | sh -s -- --version v0.1.0-alpha.1{"\n"}<span className="prompt">$</span> rustrush doctor{"\n"}<span className="prompt">$</span> rustrush demo{"\n"}<span className="prompt">$</span> docker pull golang:1.24{"\n"}<span className="prompt">$</span> docker pull rust:1{"\n"}<span className="prompt">$</span> rustrush http demo --allow-execute</code></pre>
                  <div className="command-output">
                    <span>The executable demo writes reports to</span>
                    <code>results/latest.json</code>
                    <code>results/latest.md</code>
                    <code>results/latest.svg</code>
                  </div>
                  <p className="command-note">Without Rust, the baseline can still run. The report marks the missing candidate and returns <code>INCONCLUSIVE</code>.</p>
                                    <pre className="command-extra"><code><span className="prompt">$</span> go run ./cmd/rustrush candidate --baseline-language nodejs \
                      --baseline examples/nodejs-candidate-template/baseline.js \
                      --candidate examples/nodejs-candidate-template/candidate.rs \
                      --input examples/nodejs-candidate-template/input.txt \
                      --iterations 10000 --repetitions 5 --allow-execute</code></pre>
                                    <p className="command-note">From a repository checkout, use <code>--baseline-language python</code>, or the default <code>go</code>, with the matching <code>examples/*-candidate-template</code> files. <code>--allow-execute</code> runs the supplied code with your permissions.</p>
                                  </div>
              </div>
              <div className="container-note">
                <span className="container-symbol" aria-hidden="true">[]</span>
                <p><strong>Docker isolation:</strong> executable comparisons use networkless containers; HTTP services use a dedicated isolated internal network. Containers share the host kernel and are not an absolute security boundary. No images are downloaded automatically.</p>
                <a href={`${docs}SECURITY.md`}>Security limits <span aria-hidden="true">↗</span></a>
              </div>
            </section>

            <footer className="site-footer">
              <a className="footer-brand" href="#top">
                <img src={`${base}rustrush-logo-transparent.png`} alt="" />
                <span>RustRush</span>
              </a>
              <p>Know before you rewrite: Go, Python and Node.js against Rust.</p>
              <nav aria-label="Footer links">
                <a href={`${docs}README.md`}>Developer guide</a>
                <a href={`${docs}docs/roi-model.md`}>ROI model</a>
                <a href={repo} target="_blank" rel="noreferrer">GitHub <span aria-hidden="true">↗</span></a>
              </nav>
              <span className="footer-id">R/R · EXPERIMENTAL</span>
            </footer>
          </div>
        </div>
      </main>
    </>
  );
}

export default App;
