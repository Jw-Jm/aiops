// Types describe the frozen declaration-only sample; no product imports.
import {pageVisualFixture as declared} from '../page-visual-data.mjs';
interface Resource{canonicalId:string;name:string;kind:string;namespace:string;stableId:string;domain:string;attributes:{health:string};sourceRefs:string[];lastObservedAt:string}
interface Fixture{identity:{clusterUid:string};root:Resource;neighbors:Resource[];owner:{userId:string;displayName:string};service:{serviceId:string;name:string;environment:string;team:string;resources:Resource[]};incident:{incidentId:string}}
export const fixture=declared as unknown as Fixture;
