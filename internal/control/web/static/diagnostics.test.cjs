const {test}=require('node:test');
const assert=require('node:assert/strict');
const {explainFailure,explainLog}=require('./operations.js');

test('log explanations group line numbers and never copy untrusted text',()=>{
 const result=explainLog(['OK','permission denied secret=EXAMPLE','permission denied <script>','PHP Fatal error','upstream timed out'],'nginx_error');
 assert.equal(result.length,3);
 assert.deepEqual(result[0].lines,[2,3]);
 assert.doesNotMatch(JSON.stringify(result),/EXAMPLE|script>/);
 assert.deepEqual(explainLog(['GET / HTTP/1.1 200'],'nginx_access'),[]);
});
test('failure guidance stays bounded and always uses fixed actions',()=>{
 for (const [kind,term] of [['backup','storage'],['tls','DNS'],['deploy_php_release','Composer'],['wordpress_operation','Toolkit'],['mail','quota'],['run_scheduled_task','command']]) {
   assert.match(explainFailure(kind)[1],new RegExp(term,'i'));
 }
 assert.equal(explainLog(Array(300).fill('Fatal error'),'php_fpm')[0].lines.length,250);
 assert.equal(explainFailure('__proto__')[0],'No specific cause identified');
});
