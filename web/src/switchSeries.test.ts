import { expect,it } from "vitest";
import { accountOrange,switchSeries } from "./switchSeries";
import type { Usage } from "./types";
it("keeps totals and separates destination accounts with stable orange shades",()=>{
 const d={series:[{at:"a",failovers:5,rebinds:1},{at:"b",failovers:2,rebinds:0}],switch_destinations:{A:[{at:"a",failovers:2,rebinds:1}],B:[{at:"a",failovers:3,rebinds:0},{at:"b",failovers:1,rebinds:0}]}} as unknown as Usage["providers"]["claude"];
 const s=switchSeries(d,{A:"Team A",B:"Ultra B"});
 expect(s[0].label).toBe("Failover → Team A");expect(s[1].label).toBe("Failover → Ultra B");expect(s[0].color).not.toBe(s[1].color);
 expect(s.reduce((sum,x)=>sum+x.values[0],0)).toBe(6);expect(s.reduce((sum,x)=>sum+x.values[1],0)).toBe(2);
 expect(accountOrange("A")).toBe(s[0].color);
});
