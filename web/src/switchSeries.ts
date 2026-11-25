import type { Series } from "./components/Chart";
import type { Usage } from "./types";

export function accountOrange(id: string): string {
  let hash = 2166136261;
  for (const c of id) hash = Math.imul(hash ^ c.charCodeAt(0), 16777619) >>> 0;
  return `hsl(${18 + hash % 12} 78% ${38 + (hash >>> 8) % 14 * 3}%)`;
}

export function switchSeries(data: Usage["providers"]["claude"], labels: Record<string,string>): Series[] {
  const times=data.series.map(p=>p.at);
  const series: Series[]=[];
  const recorded=times.map(()=>0);
  for (const [id,points] of Object.entries(data.switch_destinations ?? {}).sort(([a],[b])=>a.localeCompare(b))) {
    const byTime=new Map(points.map(p=>[p.at,p.failovers]));
    const values=times.map((t,i)=>{const value=byTime.get(t)??0;recorded[i]+=value;return value;});
    if(values.some(v=>v>0))series.push({key:`fo:${id}`,label:`Failover → ${labels[id]??id}`,color:accountOrange(id),values});
  }
  const unassigned=data.series.map((p,i)=>Math.max(0,p.failovers-recorded[i]));
  if(unassigned.some(v=>v>0))series.push({key:"fo:unassigned",label:"Failover → unrecorded destination",color:"var(--s2)",values:unassigned});
  series.push({key:"rb",label:"Rebinds (saved account changes)",color:"var(--s1)",values:data.series.map(p=>p.rebinds)});
  return series;
}
