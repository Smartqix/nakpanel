const test=require('node:test');
const assert=require('node:assert/strict');
const {screenshotSize,changedPixels}=require('./static/domains.js');

test('comparison rejects invalid or oversized headers before decoding',()=>{
 const png=Buffer.from('89504e470d0a1a0a0000000d49484452000005a000000384','hex');
 const read=bytes=>screenshotSize(Uint8Array.from(bytes).buffer);
 assert.deepEqual(read(png),{width:1440,height:900});
 assert.equal(read(png.subarray(0,20)),null);
 for (const [width,height] of [[0,100],[400,0],[4097,10],[2000,2001]]) {
  png.writeUInt32BE(width,16);png.writeUInt32BE(height,20);
  assert.equal(read(png),null);
 }
 png.writeUInt32BE(390,16);png[0]=0;
 assert.equal(read(png),null);
});

test('comparison marks exact color and opacity changes including transparent pixels',()=>{
 const a=new Uint8ClampedArray([80,15,21,255,0,0,0,255,1,1,1,255]);
 const b=a.slice(), diff=new Uint8ClampedArray(a.length);
 assert.equal(changedPixels(a,b,diff),0);
 b[4]=1;b[11]=254;
 assert.equal(changedPixels(a,b,diff),2);
 assert.deepEqual(Array.from(diff),[0,0,0,255,255,255,255,255,255,255,255,255]);
 assert.throws(()=>changedPixels(a,b.subarray(4),diff));
});
