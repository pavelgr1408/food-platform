const { createRequire } = require('node:module');
const { readFile } = require('node:fs/promises');
const { resolve } = require('node:path');
const frontendRequire = createRequire(resolve('frontend/package.json'));
const { chromium } = frontendRequire('playwright');

async function main() {
    const [input, plotly, output] = process.argv.slice(2);
    if (!input || !plotly || !output) throw new Error('Usage: plot.cjs SUMMARY PLOTLY_JS OUTPUT_PNG');
    const { charts } = JSON.parse(await readFile(input, 'utf8'));
    const browser = await chromium.launch();
    try {
        const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
        await page.setContent(
            '<style>body{margin:0;background:#f1f5f9;font-family:Arial,sans-serif;color:#14213d}' +
            'main{padding:24px}h1{margin:0 0 16px}article{display:grid;grid-template-columns:repeat(2,1fr);gap:12px}' +
            '.chart{height:360px;background:white;border-radius:10px;overflow:hidden}</style>' +
            '<main><h1>Food Platform · Профили нагрузки backend</h1><article></article></main>'
        );
        await page.addScriptTag({ path: resolve(plotly) });
        await page.evaluate(async (charts) => {
            const container = document.querySelector('article');
            for (const chart of charts) {
                const div = document.createElement('div');
                div.className = 'chart';
                container.append(div);
                const palette = ['#155e75', '#d97706', '#4f46e5', '#16a34a', '#b91c1c', '#0369a1', '#a21caf', '#64748b'];
                const traces = chart.series.map((trace, index) => {
                    const { mode, ...base } = trace;
                    return trace.type === 'scatter' ? { ...base, mode, marker: { color: palette[index % palette.length] } }
                        : { ...base, marker: { color: palette[index % palette.length] } };
                });
                await Plotly.newPlot(div, traces, {
                    title: { text: chart.title, x: .07 },
                    xaxis: chart.xaxis, yaxis: chart.yaxis,
                    margin: { t: 60, l: 75, r: 25, b: 90 },
                    legend: { orientation: 'h', y: -.35 },
                    font: { family: 'Arial, sans-serif', color: '#14213d', size: 12 },
                    plot_bgcolor: '#f8fafc',
                    barmode: 'group',
                }, { staticPlot: true });
            }
        }, charts);
        await page.locator('main').screenshot({ path: output });
    } finally {
        await browser.close();
    }
}

main().catch(error => {
    console.error(error);
    process.exitCode = 1;
});
