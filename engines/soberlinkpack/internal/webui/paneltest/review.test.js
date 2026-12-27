import test from 'node:test';
import assert from 'node:assert/strict';
import {planReview,fastest,changes} from '../panel/js/lib/review.js';
test('review reports local conflicts without exposing credentials',()=>{
 const plan={name:'exit',role:'server',tunnelPort:'1234',token:'hidden',key:'hidden'};
 const result=planReview(plan,[{name:'exit',role:'server',tunnelPort:1234}]);
 assert.equal(result.warnings.length,2);
 assert.ok(!JSON.stringify(result).includes('hidden'));
 assert.deepEqual(changes({token:'old',port:2},{token:'new',port:2}),['token']);
});
test('benchmark excludes failed and unmeasured paths and keeps source order',()=>{
 const rows=[{status:'down',rtt:1,mbps:900},{status:'ok',rtt:30,mbps:90},{status:'ok',rtt:9,mbps:10}];
 assert.equal(fastest(rows,'mbps'),rows[1]);
 assert.equal(fastest(rows,'rtt',true),rows[2]);
 assert.equal(fastest(rows,'uploadMbps'),undefined);
 assert.equal(rows[0].status,'down');
});