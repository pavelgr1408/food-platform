const { chromium } = require(process.env.PERF_PLAYWRIGHT_MODULE || '../../frontend/node_modules/playwright');
const fs = require('node:fs');
const path = require('node:path');
(async()=>{
  const output=process.argv[2];
  const edge=process.env.PERF_BROWSER_EDGE || '127.0.0.1';
  const grafana=process.env.PERF_BROWSER_GRAFANA || '127.0.0.1:3030';
  const interval=JSON.parse(fs.readFileSync(path.join(output,'interval.json')));
  const browser=await chromium.launch({headless:true,args:['--no-sandbox','--disable-dev-shm-usage']});
  try {
    const page=await browser.newPage({viewport:{width:1600,height:1000}});
    await page.route('**/*',route=>[edge,grafana.split(':')[0]].includes(new URL(route.request().url()).hostname)?route.continue():route.abort());
    for (const [name,url] of [['buyer',`http://${edge}:3080`],['staff',`http://${edge}:3081`],['orders',`http://${grafana}/d/food-platform-orders`],['performance',`http://${grafana}/d/food-platform-performance`]]) {
      if(process.env.PERF_GRAFANA_ONLY && !url.includes('/d/')) continue;
      const target=url.includes('/d/')?`${url}?from=${Math.floor(interval.start*1000)}&to=${Math.ceil(interval.end*1000)}&timezone=utc`:url;
      const response=await page.goto(target,{waitUntil:'domcontentloaded',timeout:30000});
      if(!response?.ok()) throw Error(`${name}: ${response?.status()}`);
      await page.waitForTimeout(3000);
      await page.screenshot({path:path.join(output,`${name}.png`),fullPage:false});
    }
  } finally {await browser.close();}
})().catch(error=>{console.error(error.message);process.exitCode=1;});
