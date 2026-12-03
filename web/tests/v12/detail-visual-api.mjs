import {pageVisualFixture as f} from './page-visual-data.mjs';
const envelope=data=>({data,requestId:'visual-protocol-fixture'});
export function detailVisualResponse({method,path,url}) {
 if(method!=='GET')return;
 if(path==='/api/v1/resources'){
  const canonical=url.searchParams.get('canonicalIds');return {json:{...envelope(canonical?f.graph.nodes.filter(n=>n.canonicalId===canonical):f.graph.nodes),meta:{nextCursor:null,partial:false,freshness:'fresh',warnings:[],summaries:{}}}};
 }
 if(path==='/api/v1/resources/by-canonical-id'||path==='/api/v1/resources/neighbors')return {json:envelope(f.graph)};
 if(path==='/api/v1/business-services')return {json:{...envelope([f.service]),meta:{nextCursor:null}}};
 if(path==='/api/v1/findings')return {json:{...envelope([f.finding]),meta:{nextCursor:null}}};
 if(path==='/api/v1/incidents')return {json:{...envelope([f.incident]),meta:{nextCursor:null}}};
}
