// Standalone visual-fixture declarations; no production implementation import.
export const visualIdentity: {tenantId:string;userId:string;clusterId:string;clusterUid:string;clusterName:string;observedAt:string};
export interface VisualResource {canonicalId:string;tenantId:string;domain:string;scope:string;apiGroup:string;kind:string;stableId:string;name:string;namespace:string;labels:Record<string,string>;attributes:{health:string};sourceRefs:string[];firstObservedAt:string;lastObservedAt:string}
export interface VisualRecord { [key:string]:any }
export const pageVisualFixture: {
 identity:typeof visualIdentity;
 clusters:VisualRecord[];
 root:VisualResource;
 neighbors:VisualResource[];
 graph:{nodes:VisualResource[];edges:VisualRecord[];observationSources:{sourceRegistrationId:string;revision:number;scopeDigest:string}[];[key:string]:any};
 owner:VisualRecord;service:VisualRecord;finding:VisualRecord;incident:VisualRecord;
};
