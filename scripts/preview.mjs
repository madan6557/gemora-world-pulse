// Self-contained, read-only export of the actual Maps component.
// Uses the website dev dependencies. No server credentials or network requests.
import {readFileSync,writeFileSync} from 'node:fs'
import {createRequire} from 'node:module'
import {fileURLToPath} from 'node:url'
const root=fileURLToPath(new URL('../../morneven-website/',import.meta.url))
const require=createRequire(root+'package.json')
let esbuildPkg
try { esbuildPkg=require('esbuild') }
catch { esbuildPkg=createRequire(fileURLToPath(new URL('../../morneven-backend/package.json',import.meta.url)))('esbuild') }
const {build}=esbuildPkg
const files=['atlas','chronicle','land'].map(s=>JSON.parse(readFileSync(root+'public/gemora/'+s+'.json','utf8')))
const output=await build({absWorkingDir:root,bundle:true,minify:true,write:false,outdir:'dist',jsx:'automatic',define:{'process.env.NODE_ENV':'"production"','import.meta.env.BASE_URL':'"./"'},
 stdin:{loader:'tsx',resolveDir:root,contents:`
 import {createRoot} from 'react-dom/client'
 import {MemoryRouter} from 'react-router-dom'
 import MapPage from './src/pages/MapPage'
 createRoot(document.getElementById("root")).render(<MemoryRouter><MapPage archiveFiles={JSON.parse(document.getElementById('survey').textContent)}/></MemoryRouter>)
 `},plugins:[{name:"archive",setup(builder){
 builder.onResolve({filter:/^(\.\/SurveyMap|@\/services\/restClient)$/},a=>({path:a.path,namespace:'archive'}))
 builder.onLoad({filter:/.*/,namespace:'archive'},()=>({contents:'export default function Field(){return null};export const getApiBaseUrl=()=>"";export const apiRequest=()=>Promise.reject()'}))
 }}]})
const get=ext=>output.outputFiles.find(f=>f.path.endsWith(ext)).text
const html=`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Gemora · World atlas · 64 YAR</title>
<style>*{box-sizing:border-box;border:0 solid}body,h1,h2,h3,p,dl,dd{margin:0}body{background:#101a2c}button{background:none;padding:0}input{margin:0}svg{display:block}button,select{font:inherit}button:disabled{cursor:default}a{text-decoration:none}input{border:0}${get('.css')}.gem .gem-status:disabled{opacity:1}.gem{min-height:100dvh}.gem-body{height:max(540px,calc(100dvh - 147px))}@media(max-width:930px){.gem-body{height:auto}}</style>
<div id="root"></div><script type="application/json" id="survey">${JSON.stringify(files).replaceAll('<','\\u003c')}</script><script>${get('.js').replace(/<\/script/ig,'<\\/script')}</script></html>`
writeFileSync(new URL('../docs/Gemora-Atlas-64.html',import.meta.url),html)

