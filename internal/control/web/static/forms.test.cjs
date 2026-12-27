const test = require('node:test');
const assert = require('node:assert/strict');
const forms = require('./forms.js');

// Just enough of a document to check where an error lands.
class Node {
 constructor(tag, attrs = {}, children = []) {this.tag=tag;this.attrs={...attrs};this.dataset={};this.childNodes=[];this.parentNode=null;this.type=attrs.type||'';this.ownerDocument={createElement:name=>new Node(name)};children.forEach(child=>this.append(child));}
 get parentElement() {return this.parentNode;}
 get previousElementSibling() {const all=this.parentNode?this.parentNode.childNodes:[];return all[all.indexOf(this)-1]||null;}
 setAttribute(name,value) {this.attrs[name]=String(value);} getAttribute(name) {return this.attrs[name]??null;} removeAttribute(name) {delete this.attrs[name];}
 hasAttribute(name) {return Object.hasOwn(this.attrs,name)||Object.hasOwn(this.dataset,name.replace(/^data-/,'').replace(/-(\w)/g,(_,c)=>c.toUpperCase()));}
 place(node,index) {if(typeof node==='string')node={text:node};else if(node.remove&&node.parentNode)node.remove();node.parentNode=this;this.childNodes.splice(index,0,node);}
 append(...nodes) {nodes.forEach(node=>this.place(node,this.childNodes.length));} prepend(node) {this.place(node,0);}
 insertBefore(node,before) {this.place(node,this.childNodes.indexOf(before));} after(node) {this.parentNode.place(node,this.parentNode.childNodes.indexOf(this)+1);}
 remove() {const all=this.parentNode.childNodes;all.splice(all.indexOf(this),1);this.parentNode=null;}
 matches(selector) {return selector.split(',').some(part=>{part=part.trim();const attr=part.match(/^\[([\w-]+)(?:="(.*)")?\]$/);if(attr)return this.hasAttribute(attr[1])&&(!attr[2]||this.attrs[attr[1]]===attr[2]);if(part[0]==='.')return (this.className||this.attrs.class||'').split(' ').includes(part.slice(1));return this.tag===part;});}
 closest(selector) {for(let node=this;node;node=node.parentNode)if(node.matches(selector))return node;return null;}
 querySelectorAll(selector) {const found=[];const visit=node=>(node.childNodes||[]).forEach(child=>{if(child.matches&&child.matches(selector))found.push(child);visit(child);});visit(this);return found;}
 querySelector(selector) {return this.querySelectorAll(selector)[0]||null;}
 focus() {this.focused=true;} scrollIntoView() {}
}
function form(...children) {
 const node=new Node('form',{},children);
 Object.defineProperty(node,'elements',{get(){const all={};['input','select','textarea'].forEach(tag=>node.querySelectorAll(tag).forEach(field=>{all[field.attrs.name]=field;}));return all;}});
 return node;
}

test('a field error sits in that field, is announced, and leaves the value alone', () => {
 const input=new Node('input',{name:'domain',type:'text','aria-describedby':'domain-help'});input.value='bad domain';
 const label=new Node('label',{},[input]),group=new Node('details',{},[label]),page=form(group);
 const error=forms.showError(page,{field:'domain',message:'Enter a domain such as example.com.'});
 assert.equal(error.parentNode,label);assert.equal(error.textContent,'Enter a domain such as example.com.');
 assert.equal(input.attrs['aria-invalid'],'true');assert.equal(input.attrs['aria-describedby'],'domain-help '+error.id);
 assert.equal(input.value,'bad domain');assert.equal(input.focused,true);assert.equal(group.open,true,'a closed section hid the error');
 forms.clearErrors(page);
 assert.equal(input.attrs['aria-invalid'],undefined);assert.equal(input.attrs['aria-describedby'],'domain-help');assert.equal(page.querySelectorAll('[data-np-field-error]').length,0);
});
test('a second refusal replaces the first', () => {
 const input=new Node('input',{name:'domain',type:'text'}),page=form(new Node('label',{},[input]));
 forms.showError(page,{field:'domain',message:'First'});forms.showError(page,{message:'Second'});
 assert.equal(page.querySelectorAll('[data-np-field-error]').length,0);assert.equal(page.querySelectorAll('[data-np-form-error]').length,1);
 assert.equal(input.attrs['aria-invalid'],undefined);
});
test('an unknown field falls back to one focused message at the top of the form', () => {
 const page=form(new Node('label',{},[new Node('input',{name:'domain',type:'text'})]));
 const error=forms.showError(page,{field:'missing',message:'Not saved.'});
 assert.equal(page.childNodes[0],error);assert.equal(error.attrs.role,'alert');assert.equal(error.focused,true);
});
test('a protected form without a password field gains one when the server asks', () => {
 const actions=new Node('div',{class:'np-dialog-actions'}),page=form(actions);
 forms.showError(page,{field:'current_password',message:'Enter your panel password to continue.'});
 const field=page.querySelector('input');
 assert.equal(field.type,'password');assert.equal(field.name,'current_password');assert.ok(page.childNodes.indexOf(field.parentNode)<page.childNodes.indexOf(actions));
});
test('refusals keep the field name, and other responses still explain themselves', async () => {
 const reply=(body,type,status=422)=>new Response(body,{status,headers:{'Content-Type':type}});
 assert.deepEqual(await forms.readFailure(reply('{"error":"Too long","field":"name"}','application/json')),{status:422,field:'name',message:'Too long'});
 assert.equal((await forms.readFailure(reply('<p>x</p>','text/html'),()=>'Read from page')).message,'Read from page');
 assert.equal((await forms.readFailure(reply('no','text/plain',403))).message,'The action failed (HTTP 403)');
 assert.equal((await forms.readFailure(reply('not json','application/json',400))).message,'The action failed (HTTP 400)');
});
function addon(name,before,now) {const box=new Node('input',{type:'checkbox','data-np-addon-name':name});box.dataset.npAddonName=name;box.defaultChecked=before;box.checked=now;return box;}
test('add-on changes are named, and a removal asks first', () => {
 const summary=new Node('p',{'data-np-addon-changes':''}),button=new Node('button',{type:'submit'});
 const extra=addon('Extra backups',true,true),page=form(extra,addon('More disk',false,false),summary,button);
 forms.updateAddons(page);assert.equal(button.disabled,true);assert.equal(summary.hidden,true);assert.equal(button.getAttribute('data-np-confirm'),null);
 extra.checked=false;forms.updateAddons(page);
 assert.equal(button.disabled,false);assert.equal(summary.textContent,'Removes Extra backups.');assert.match(button.getAttribute('data-np-confirm'),/^Remove Extra backups\?/);
 extra.checked=true;forms.updateAddons(page);assert.equal(button.getAttribute('data-np-confirm'),null,'a stale confirmation survived');
});
test('bulk confirmations state the customers and websites that are really ticked', () => {
 const boxes=[['2'],['3']].map(([sites])=>{const box=new Node('input',{});box.dataset.npSites=sites;return box;});
 const button=new Node('button',{'data-np-confirm-template':'Suspend {count} selected? {sites} go offline.'});
 button.form={querySelectorAll:selector=>selector==='[data-np-bulk-check]:checked'?boxes:[]};
 forms.bulkConfirmation(button);assert.equal(button.getAttribute('data-np-confirm'),'Suspend 2 selected? 5 websites go offline.');
});
test('a page that loads before the router still gets its forms, and later pages too', () => {
 const vm=require('node:vm'),source=require('node:fs').readFileSync(require.resolve('./forms.js'),'utf8');
 for(const readyState of ['loading','interactive']){
  const events={},mounts=[];let mounted=0;
  const document={readyState,addEventListener:(type,fn)=>{(events[type]||=[]).push(fn);},querySelectorAll:()=>{mounted++;return [];},querySelector:()=>null};
  const window={document};
  vm.runInNewContext(source,{window,document,URLSearchParams,FormData});
  assert.equal(mounted,0,'started before the router was there');
  window.NakpanelUI.lifecycle={onMount:fn=>mounts.push(fn)}; // navigation.js, the next script.
  events.DOMContentLoaded.forEach(fn=>fn());
  assert.ok(mounted>0);assert.equal(mounts.length,1,'pages opened later are not prepared');
 }
});
