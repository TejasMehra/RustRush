import { useEffect, useRef, useState } from "react";

const repo = "https://github.com/TejasMehra/RustRush";
const release = `${repo}/releases/tag/v0.3.0-alpha.1`;
const install = "curl -fsSL https://raw.githubusercontent.com/TejasMehra/RustRush/v0.3.0-alpha.1/scripts/install.sh | sh -s -- --version v0.3.0-alpha.1";
const base = import.meta.env.BASE_URL;

function GitHubMark() {
  return (
    <svg aria-hidden="true" viewBox="0 0 24 24" fill="currentColor">
      <path d="M12 .75a11.25 11.25 0 0 0-3.56 21.92c.56.1.77-.24.77-.54v-1.9c-3.14.69-3.8-1.33-3.8-1.33-.51-1.3-1.25-1.65-1.25-1.65-1.02-.7.08-.69.08-.69 1.13.08 1.72 1.16 1.72 1.16 1 1.71 2.63 1.22 3.27.93.1-.73.39-1.23.7-1.51-2.51-.29-5.15-1.26-5.15-5.56 0-1.23.44-2.23 1.16-3.01-.12-.29-.5-1.43.11-2.97 0 0 .94-.3 3.09 1.15a10.7 10.7 0 0 1 5.62 0c2.15-1.46 3.09-1.15 3.09-1.15.61 1.54.23 2.68.11 2.97.72.78 1.16 1.78 1.16 3.01 0 4.31-2.65 5.27-5.17 5.55.4.35.76 1.03.76 2.08v3.08c0 .3.21.65.78.54A11.25 11.25 0 0 0 12 .75Z" />
    </svg>
  );
}

function StarLink({ className = "" }: { className?: string }) {
  return (
    <a className={`star-link ${className}`} href={repo} target="_blank" rel="noreferrer">
      <GitHubMark />
      <span>Star on GitHub</span>
      <svg className="star-icon" aria-hidden="true" viewBox="0 0 24 24" fill="none">
        <path d="m12 3 2.7 5.5 6.1.9-4.4 4.3 1 6.1-5.4-2.9-5.4 2.9 1-6.1-4.4-4.3 6.1-.9L12 3Z" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round" />
      </svg>
    </a>
  );
}

function HeroSurface() {
  const surface = useRef<SVGSVGElement>(null);

  useEffect(() => {
    const svg = surface.current;
    const hero = svg?.closest<HTMLElement>(".hero");
    if (!svg || !hero) return;
    const layers = Array.from(svg.querySelectorAll<SVGGElement>("[data-layer]"));
    const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
    let active = true;
    let frame = 0;
    let elapsed = 0, previousTime = 0;
    let x = 0, y = 0, targetX = 0, targetY = 0;

    const clearMotion = () => {
      cancelAnimationFrame(frame);
      frame = 0;
      previousTime = 0;
      x = y = targetX = targetY = 0;
      layers.forEach((layer) => layer.removeAttribute("transform"));
    };
    const draw = (time: number) => {
      frame = 0;
      if (motion.matches) { clearMotion(); return; }
      if (!active || document.hidden) return;
      if (previousTime) elapsed += Math.min(time - previousTime, 50);
      previousTime = time;
      x += (targetX - x) * 0.075;
      y += (targetY - y) * 0.075;
      layers.forEach((layer, index) => {
        const depth = index + 1;
        const driftX = Math.sin(elapsed / (8000 + index * 1900) + index) * (12 + index * 8);
        const driftY = Math.cos(elapsed / (10000 + index * 1700) + index) * (7 + index * 5);
        layer.setAttribute("transform", `translate(${(x * depth * 10 + driftX).toFixed(2)} ${(y * depth * 6 + driftY).toFixed(2)}) rotate(${(x * depth * 0.3).toFixed(2)} 720 400)`);
      });
      frame = requestAnimationFrame(draw);
    };
    const schedule = () => {
      if (!frame && active && !document.hidden && !motion.matches) frame = requestAnimationFrame(draw);
    };
    const move = (event: PointerEvent) => {
      if (event.pointerType === "touch") return;
      const bounds = hero.getBoundingClientRect();
      targetX = Math.max(-1, Math.min(1, (event.clientX - bounds.left) / bounds.width * 2 - 1));
      targetY = Math.max(-1, Math.min(1, (event.clientY - bounds.top) / bounds.height * 2 - 1));
      schedule();
    };
    const reset = () => { targetX = 0; targetY = 0; schedule(); };
    const motionChanged = () => {
      if (motion.matches) clearMotion();
      else schedule();
    };
    const visibilityChanged = () => {
      if (document.hidden) { cancelAnimationFrame(frame); frame = 0; previousTime = 0; }
      else schedule();
    };
    const observer = typeof IntersectionObserver === "undefined" ? null : new IntersectionObserver(([entry]) => {
      active = entry.isIntersecting;
      if (!active) { cancelAnimationFrame(frame); frame = 0; previousTime = 0; }
      else schedule();
    });
    observer?.observe(hero);
    hero.addEventListener("pointermove", move);
    hero.addEventListener("pointerleave", reset);
    motion.addEventListener("change", motionChanged);
    document.addEventListener("visibilitychange", visibilityChanged);
    schedule();
    return () => {
      cancelAnimationFrame(frame);
      observer?.disconnect();
      hero.removeEventListener("pointermove", move);
      hero.removeEventListener("pointerleave", reset);
      motion.removeEventListener("change", motionChanged);
      document.removeEventListener("visibilitychange", visibilityChanged);
    };
  }, []);

  return (
    <svg ref={surface} className="hero-surface" viewBox="0 0 1440 900" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
      <defs>
        <linearGradient id="surface-tone" x1="0" x2="1" y1="0" y2="1">
          <stop stopColor="#b95537" stopOpacity=".60" />
          <stop offset=".5" stopColor="#e7824c" stopOpacity=".30" />
          <stop offset="1" stopColor="#393731" stopOpacity=".12" />
        </linearGradient>
        <linearGradient id="surface-shadow" x1="0" x2="1" y1="1" y2="0">
          <stop stopColor="#11110f" stopOpacity=".84" />
          <stop offset=".55" stopColor="#393731" stopOpacity=".20" />
          <stop offset="1" stopColor="#11110f" stopOpacity=".78" />
        </linearGradient>
        <linearGradient id="surface-fold" x1="0" x2="1" y1="1" y2="0">
          <stop stopColor="#e7824c" stopOpacity=".04" />
          <stop offset=".48" stopColor="#e7824c" stopOpacity=".5" />
          <stop offset="1" stopColor="#b95537" stopOpacity=".05" />
        </linearGradient>
        <filter id="surface-soft" x="-25%" y="-25%" width="150%" height="150%"><feGaussianBlur stdDeviation="54" /></filter>
        <filter id="surface-fine"><feTurbulence type="fractalNoise" baseFrequency=".7" numOctaves="3" seed="12" /><feColorMatrix type="saturate" values="0" /></filter>
      </defs>
      <g filter="url(#surface-soft)">
        <g data-layer="1">
          <path d="M-280 150C-50-110 305-110 565 63c185 123 413 112 639-25 210-128 430-89 593 83l-12 775-2061 80Z" fill="url(#surface-tone)" />
          <path d="M1010-160c155 68 233 187 371 197 108 8 232-44 363-4l-38 303c-156-52-272-47-391-100-155-69-153-181-305-396Z" fill="#11110f" fillOpacity=".56" />
        </g>
        <g data-layer="2">
          <path d="M-205 498C-34 310 187 253 396 302c238 56 376-22 525-151 148-128 422-95 687 64l32 519c-287-144-536-177-736-80-214 104-408 177-650 141-208-31-358-112-459-297Z" fill="#b95537" fillOpacity=".53" />
          <path d="M-180 585C80 370 261 389 409 423c206 48 341-2 500-133 168-138 375-156 687-42-210-27-366 64-533 192-196 151-402 216-644 168-195-39-368-13-599 83Z" fill="url(#surface-fold)" />
          <path d="M-110 709c155-149 305-188 475-165 178 24 318 21 457-33-158 107-284 137-482 125-174-11-312 26-450 143Z" fill="#11110f" fillOpacity=".32" />
        </g>
        <g data-layer="3">
          <path d="M-180 674C59 438 242 452 411 513c260 94 477 35 655-57 167-86 410-71 623 126l61 365H-205Z" fill="url(#surface-shadow)" />
        </g>
      </g>
      <rect width="1440" height="900" filter="url(#surface-fine)" opacity=".055" />
    </svg>
  );
}

function HeroAscii() {
  const canvasRef = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    const hero = canvas?.closest<HTMLElement>(".hero");
    const context = canvas?.getContext("2d");
    if (!canvas || !hero || !context) return;

    const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
    const cells = new Map<string, { x: number; y: number; glyph: string; born: number; touched: number; strength: number }>();
    const spacing = 12;
    const radius = 145;
    const glyphs = ".,:+*xo/\\";
    let active = true;
    let frame = 0;
    let pending: { x: number; y: number } | null = null;
    let width = 0, height = 0;

    const clear = () => {
      cancelAnimationFrame(frame);
      frame = 0;
      pending = null;
      cells.clear();
      context.clearRect(0, 0, width, height);
    };
    const resize = () => {
      clear();
      const bounds = hero.getBoundingClientRect();
      width = bounds.width;
      height = bounds.height;
      const ratio = Math.min(window.devicePixelRatio || 1, 2);
      canvas.width = Math.round(width * ratio);
      canvas.height = Math.round(height * ratio);
      context.setTransform(ratio, 0, 0, ratio, 0, 0);
      context.font = "11px monospace";
      context.textBaseline = "middle";
      context.fillStyle = "#e8e1d5";
    };
    const draw = (time: number) => {
      frame = 0;
      if (!active || document.hidden || motion.matches) { clear(); return; }
      if (pending) {
        const pointer = pending;
        pending = null;
        const minX = Math.floor((pointer.x - radius) / spacing);
        const maxX = Math.ceil((pointer.x + radius) / spacing);
        const minY = Math.floor((pointer.y - radius) / spacing);
        const maxY = Math.ceil((pointer.y + radius) / spacing);
        for (let row = minY; row <= maxY; row++) {
          for (let col = minX; col <= maxX; col++) {
            const x = col * spacing;
            const y = row * spacing;
            if (x < 0 || y < 0 || x > width || y > height) continue;
            const distance = Math.hypot(x - pointer.x, y - pointer.y) / radius;
            const pattern = Math.sin(col * .38 + Math.sin(row * .23) * 2) + Math.cos(row * .31 - col * .16);
            if (distance >= 1 || pattern < .12) continue;
            const key = `${col},${row}`;
            const existing = cells.get(key);
            const glyphIndex = Math.abs((col * 17 + row * 31) % glyphs.length);
            cells.set(key, {
              x, y, glyph: glyphs[glyphIndex], born: existing?.born ?? time, touched: time,
              strength: (1 - distance * .7) * Math.min(1, (pattern - .12) * 1.5),
            });
          }
        }
        while (cells.size > 3500) {
          const oldest = cells.keys().next().value;
          if (oldest === undefined) break;
          cells.delete(oldest);
        }
      }
      context.clearRect(0, 0, width, height);
      cells.forEach((cell, key) => {
        const age = time - cell.touched;
        if (age >= 1800) { cells.delete(key); return; }
        const fadeIn = Math.min(1, (time - cell.born) / 180);
        const fadeOut = Math.max(0, 1 - age / 1800);
        context.globalAlpha = .32 * cell.strength * fadeIn * fadeOut * fadeOut;
        context.fillText(cell.glyph, cell.x, cell.y);
      });
      context.globalAlpha = 1;
      if (cells.size || pending) frame = requestAnimationFrame(draw);
    };
    const move = (event: PointerEvent) => {
      if (event.pointerType === "touch" || !active || document.hidden || motion.matches) return;
      const bounds = hero.getBoundingClientRect();
      pending = { x: event.clientX - bounds.left, y: event.clientY - bounds.top };
      if (!frame) frame = requestAnimationFrame(draw);
    };
    const motionChanged = () => { if (motion.matches) clear(); };
    const visibilityChanged = () => { if (document.hidden) clear(); };
    const observer = typeof IntersectionObserver === "undefined" ? null : new IntersectionObserver(([entry]) => {
      active = entry.isIntersecting;
      if (!active) clear();
    });
    resize();
    observer?.observe(hero);
    hero.addEventListener("pointermove", move);
    window.addEventListener("resize", resize);
    motion.addEventListener("change", motionChanged);
    document.addEventListener("visibilitychange", visibilityChanged);
    return () => {
      clear();
      observer?.disconnect();
      hero.removeEventListener("pointermove", move);
      window.removeEventListener("resize", resize);
      motion.removeEventListener("change", motionChanged);
      document.removeEventListener("visibilitychange", visibilityChanged);
    };
  }, []);

  return <canvas ref={canvasRef} className="hero-ascii" aria-hidden="true" />;
}

const measurements = [
  { language: "Python", original: "376.795", rust: "9.885", verdict: "Inconclusive" },
  { language: "Go", original: "12.590", rust: "7.748", verdict: "Inconclusive" },
  { language: "JavaScript", original: "28.877", rust: "13.919", verdict: "Investigate further" },
];

function App() {
  const [copied, setCopied] = useState<"idle" | "copied" | "error">("idle");
  const copyInstall = async () => {
    try {
      await navigator.clipboard.writeText(install);
      setCopied("copied");
    } catch {
      setCopied("error");
    }
  };

  return (
    <>
      <a className="skip-link" href="#main">Skip to content</a>
      <header className="site-header">
        <div className="header-inner">
          <a className="brand" href="#top" aria-label="RustRush home">
            <img src={`${base}rustrush-logo-transparent.png`} alt="" />
            <span>RustRush</span>
          </a>
          <nav className="navigation" aria-label="Main navigation">
            <a href="#output">Example output</a>
            <a href="#how">How it works</a>
            <a href="#evidence">Evidence</a>
            <a href="#start">Get started</a>
          </nav>
          <StarLink className="header-star" />
        </div>
      </header>

      <main id="main">
        <section className="hero" id="top" aria-labelledby="hero-title">
          <HeroSurface />
          <HeroAscii />
          <div className="hero-inner">
            <div className="hero-copy">
              <h1 id="hero-title">Know before you rewrite.</h1>
              <p>Find out whether your Python, Go, JavaScript or TypeScript code could benefit from Rust, before committing to a rewrite.</p>
              <p className="hero-detail">RustRush automatically generates and benchmarks Rust alternatives for supported functions. No handwritten Rust required.</p>
              <div className="hero-actions">
                <a className="button button-primary" href="#start">Get started <span aria-hidden="true">↗</span></a>
                <StarLink />
              </div>
            </div>
          </div>
          <a className="hero-down" href="#output">See an example <span aria-hidden="true">↓</span></a>
        </section>

        <section className="showcase section-wrap" id="output" aria-labelledby="output-title">
          <div className="showcase-intro">
            <div>
              <p className="eyebrow">A closer look</p>
              <h2 id="output-title">From a command<br />to a clearer decision.</h2>
            </div>
            <p>See what an assessment found, what was generated, and where the evidence stops.</p>
          </div>

          <div className="assessment-visual">
            <div className="visual-header">
              <div><img className="visual-mark" src={`${base}rustrush-logo-transparent.png`} alt="" /><span>Assessment example</span></div>
              <span>JavaScript → Rust</span>
            </div>
            <div className="visual-body">
              <div className="visual-report">
                <p className="visual-kicker">01 / CLI REPORT EXCERPT</p>
                <p className="visual-command"><span>$</span> rustrush assess demo<br />&nbsp;&nbsp;--language javascript --allow-execute</p>
                <div className="report-lines">
                  <p><span>Selected</span><strong>invoice/total.js:3 total</strong></p>
                  <p><span>Rust candidate</span><strong>automatically generated</strong></p>
                  <p><span>Correctness</span><strong className="passed">PASSED · 5 cases</strong></p>
                  <p><span>Recommendation</span><strong>Worth investigating this function</strong></p>
                </div>
                <div className="case-indicator"><span aria-hidden="true"><i /><i /><i /><i /><i /></span> 1 supplied input + 4 generated cases</div>
              </div>
              <div className="visual-results">
                <p className="visual-kicker">02 / MEDIAN COMPONENT TIME</p>
                <div className="result-heading"><div><strong>2.07<span>×</span></strong><p>observed component ratio</p></div><span className="result-badge">Investigate further</span></div>
                <div className="chart" aria-label="JavaScript median 28.877 milliseconds; generated Rust median 13.919 milliseconds.">
                  <div className="chart-row"><div><span>JavaScript</span><strong>28.877 ms</strong></div><div className="chart-track"><span className="chart-baseline" /></div></div>
                  <div className="chart-row"><div><span>Generated Rust</span><strong>13.919 ms</strong></div><div className="chart-track"><span className="chart-rust" /></div></div>
                </div>
                <p className="visual-caveat">A local synthetic microbenchmark—not a production speedup. Matching cases do not prove equivalence.</p>
              </div>
            </div>
            <div className="visual-footer"><span>Illustrated from a real CLI report · macOS ARM64 / Linux ARM64 Docker</span><span>Results vary by workload</span></div>
          </div>

          <div className="output-details">
            <div className="output-description">
              <p className="visual-kicker">WHAT YOU TAKE AWAY</p>
              <h3>Evidence you can inspect.</h3>
              <p>RustRush saves a readable report, machine-readable results, and the generated candidate so you can review the work yourself. Add <code>--share-safe-html</code> for a summary without source or paths.</p>
              <div className="output-files"><span>assessment.md</span><span>assessment.json</span><span>candidate.rs</span></div>
            </div>
            <div className="code-sample">
              <div className="code-header"><span>candidate.rs</span><span>Generated Rust · excerpt</span></div>
              <pre><code><span>fn</span>{" candidate(values: &[i64]) -> Result<i64, &'static str> {\n    let mut rr_result: i64 = 0_i64;\n    for &rr_value in values {\n        if (rr_value > 0_i64) {\n            rr_result = __rustrush_add(rr_result,\n                __rustrush_mul(rr_value, 3_i64)?)?;\n        }\n    }\n    Ok(rr_result)\n}"}</code></pre>
              <p>Formatting adjusted for display; helper functions omitted.</p>
            </div>
          </div>
        </section>

        <section className="intro section-wrap" id="how">
          <div className="section-label">A smaller question, answered locally</div>
          <div className="intro-copy">
            <h2>Start with the code<br />that matters.</h2>
            <p>A rewrite is a big decision. RustRush helps you investigate a focused function first: profile the original, generate a Rust candidate, check the results, and measure both.</p>
            <p>By default it runs locally in isolated Docker containers with your permission. Experimental AI requires separate consent to send source. It does not rewrite your application or predict production performance.</p>
          </div>
        </section>

        <section className="product section-wrap" aria-labelledby="product-title">
          <div className="product-copy">
            <p className="eyebrow">From source to evidence</p>
            <h2 id="product-title">One command.<br />A real assessment.</h2>
            <p>Try the included example without a checkout, input fixtures, or a Rust implementation of your own.</p>
            <a className="text-link" href={`${repo}#automatic-assessment`}>Explore supported functions <span aria-hidden="true">↗</span></a>
          </div>
          <div className="terminal" aria-label="Excerpt from a real RustRush assessment">
            <div className="terminal-header"><span>RustRush assessment</span><span>macOS ARM64 · Docker</span></div>
            <pre><code><span className="terminal-command">$ rustrush assess demo --language python --allow-execute</span>{"\n\n"}Rust candidate: automatically generated{"\n"}Selected: app/invoices.py:1 invoice_total{"\n"}Correctness: PASSED (5 cases){"\n"}Recommendation: Inconclusive{"\n\n"}Baseline: median 376.795 ms{"\n"}Rust candidate: median 9.885 ms{"\n\n"}<span className="terminal-muted">A batched process sample was shorter than 10 ms;{"\n"}startup and timer overhead may dominate.</span></code></pre>
            <p className="terminal-caption">Excerpt from a real synthetic run. Times vary between runs.</p>
          </div>
        </section>

        <section className="evidence section-wrap" id="evidence">
          <div className="evidence-heading">
            <div><p className="eyebrow">Read the evidence</p><h2>Measured, not promised.</h2></div>
            <p>Historical v0.2.0-alpha.1 numerical demos on macOS ARM64 with Linux ARM64 Docker. Five correctness cases passed for each function.</p>
          </div>
          <div className="table-scroll">
            <table>
              <thead><tr><th>Original language</th><th>Original</th><th>Generated Rust</th><th>Verdict</th></tr></thead>
              <tbody>{measurements.map((row) => (
                <tr key={row.language}><th scope="row">{row.language}</th><td>{row.original} ms</td><td>{row.rust} ms</td><td>{row.verdict}</td></tr>
              ))}</tbody>
            </table>
          </div>
          <p className="evidence-note">Python and Go include startup and parsing. JavaScript excludes startup and warm-up. These synthetic batches cannot predict application speedups.</p>
        </section>

        <section className="start section-wrap" id="start">
          <div className="start-copy">
            <p className="eyebrow">Get started</p>
            <h2>Try it on<br />your machine.</h2>
            <p>Install the experimental alpha, start Docker, and prepare the local images. RustRush never pulls images or runs project code without your consent.</p>
            <a className="text-link" href={release}>View the v0.3.0-alpha.1 release <span aria-hidden="true">↗</span></a>
          </div>
          <div className="start-steps">
            <div className="step"><span>01</span><div><h3>Install RustRush</h3><p>macOS and Linux · ARM64 and AMD64 · Add <code>~/.local/bin</code> to PATH</p><div className="copy-row"><code>{install}</code><button type="button" onClick={copyInstall} aria-label="Copy installation command">Copy</button></div><p className="copy-status" role="status">{copied === "copied" ? "Copied." : copied === "error" ? "Could not copy. Select the command above to copy it." : ""}</p><a className="small-link" href={release}>Windows downloads · automatic assessment requires macOS or Linux ↗</a></div></div>
            <div className="step"><span>02</span><div><h3>Prepare Docker</h3><p>Pull <code>rust:1</code>, <code>golang:1.24</code>, and <code>python:3</code> locally. For JavaScript or TypeScript, pull <code>node:22</code> (22.18+ for TypeScript).</p></div></div>
            <div className="step"><span>03</span><div><h3>Run an assessment</h3><code className="command">rustrush assess demo --language python --allow-execute</code><p>Also try <code>go</code>, <code>javascript</code>, <code>typescript</code> or <code>python-record-total</code>. For your own project, run <code>rustrush assess .</code> and select a supported function and input.</p><a className="small-link" href={`${repo}/blob/main/docs/assessment-testing.md`}>Read the assessment guide ↗</a></div></div>
          </div>
        </section>

        <section className="closing section-wrap">
          <div>
            <p className="eyebrow">Open source, by design</p>
            <h2>Built in the open.</h2>
            <p>Try RustRush on your code. Help expand compiler support, language adapters, correctness tests, and fair performance measurement. Python supports limited text and record operations. JavaScript and TypeScript can filter records. Record timings are inconclusive because Rust receives pre-extracted fields.</p>
            <div className="closing-actions"><StarLink /><a className="text-link" href={`${repo}/issues`}>Report an issue <span aria-hidden="true">↗</span></a></div>
          </div>
          <div className="community-links" aria-label="Explore the RustRush project">
            <a href={repo}>
              <span><small>01 / EXPLORE</small><strong>Browse the source</strong><span>See how RustRush works.</span></span>
              <span aria-hidden="true">↗</span>
            </a>
            <a href={`${repo}/issues`}>
              <span><small>02 / CONTRIBUTE</small><strong>Share your feedback</strong><span>Help make the next release better.</span></span>
              <span aria-hidden="true">↗</span>
            </a>
          </div>
        </section>
      </main>
      <footer className="footer section-wrap">
        <a className="brand" href="#top"><img src={`${base}rustrush-logo-transparent.png`} alt="" /><span>RustRush</span></a>
        <p>Know before you rewrite.</p>
        <nav aria-label="Footer navigation"><a href={repo}>GitHub</a><a href={release}>Latest release</a><a href={`${repo}/issues`}>Issues</a><a href={`${repo}/blob/main/SECURITY.md`}>Security</a></nav>
      </footer>
    </>
  );
}

export default App;
