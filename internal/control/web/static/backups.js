(function () {
  'use strict';
  function matchesBackup(domain,text,query,selected) {return (!selected||domain===selected)&&(domain+' '+text).toLowerCase().includes((query||'').toLowerCase());}
  function backupStateSignature(states) {return Object.keys(states).sort().map(function(id){return id+':'+states[id];}).join('|');}
  function backupPending(states) {return Object.values(states).some(function(s){return s==='pending'||s==='deleting';});}
  function backupOperationMessage(removing,states,ids){
    if(removing){
      if(ids.every(function(id){return !Object.hasOwn(states,id);}))return 'Selected backups removed. Other recovery points were preserved.';
      if(ids.some(function(id){return states[id]==='delete_failed';}))return 'A selected backup could not be removed. Review its error before retrying.';
      return 'Removing the selected backups. Other recovery points are preserved.';
    }
    if(states[ids[0]]==='active')return 'Backup created. The recovery point is ready.';
    if(states[ids[0]]==='failed')return 'Backup creation failed. Review the recovery point error.';
    return 'Creating your backup. This list updates automatically.';
  }
  if(typeof module!=='undefined'&&module.exports)module.exports={matchesBackup:matchesBackup,backupStateSignature:backupStateSignature,backupPending:backupPending,backupOperationMessage:backupOperationMessage};
  if(typeof window==='undefined'||!window.NakpanelUI)return;
  var ui=window.NakpanelUI,document=window.document,dialog=document.getElementById('np-backup-removal-dialog'),timer,previewGeneration=0,watching=false,started=0;
  ui.kit.onDialog('close',function(dialog){
    // Skipping a safety copy is a decision for this restore only.
    var safety=dialog.querySelector('form[action="/restores"] [name="backup_first"]');
    if(safety)safety.checked=safety.defaultChecked;
  });
  function manager(){return document.querySelector('[data-np-backup-manager]');}
  function managerURL(){var url=new URL(window.location.href);url.searchParams.set('tab','backups');url.searchParams.delete('notice');url.hash='';return url;}
  function showError(form,message){var node=form.querySelector('[data-np-backup-error]');if(!node){node=document.createElement('p');node.className='np-notice np-notice-fail';node.setAttribute('role','alert');form.append(node);}node.textContent=message;node.hidden=false;}
  function announce(message){var root=manager(),node=root&&root.querySelector('[data-np-backup-progress]');if(node){node.textContent=message;node.hidden=false;}}
  function filter(){
    var root=manager();if(!root)return;
    var searchEl=root.querySelector('[data-np-backup-search]'),domainEl=root.querySelector('[data-np-backup-domain]');
    var q=searchEl?searchEl.value:'',domain=domainEl?domainEl.value:'',count=0,selected=0,available=0;
    var rows=root.querySelectorAll('[data-np-backup-row]');
    rows.forEach(function(row){
      row.hidden=!matchesBackup(row.dataset.backupDomain,row.dataset.backupSearch,q,domain);
      var box=row.querySelector('[data-np-backup-check]');if(row.hidden&&box)box.checked=false;
      if(!row.hidden){count++;if(box&&!box.disabled)available++;if(box&&box.checked)selected++;}
    });
    var removeBtn=root.querySelector('[data-np-backup-remove-selected]');if(removeBtn)removeBtn.disabled=selected===0;
    var countEl=root.querySelector('[data-np-backup-selection-count]');if(countEl)countEl.textContent=selected+' selected';
    var all=root.querySelector('[data-np-backup-select-all]');if(all){all.checked=selected>0&&selected===available;all.indeterminate=selected>0&&selected<available;}
    var empty=root.querySelector('[data-np-backup-no-results]');if(empty)empty.hidden=rows.length===0||count>0;
  }
  async function request(url,options){
    var controller=new AbortController(),timeout=setTimeout(function(){controller.abort();},15000);
    try{return await(await ui.fetch(url,Object.assign({},options||{},{signal:controller.signal}))).json();}finally{clearTimeout(timeout);}
  }
  async function preview(url,opener){
    var own=++previewGeneration,owner=manager();
    try{var result=await request(url);if(own!==previewGeneration||!owner||!owner.isConnected)return;dialog.innerHTML=result.html;ui.dialogs.open(dialog,opener);}catch(error){if(own===previewGeneration&&owner&&owner.isConnected)announce(error.message||'Could not load confirmation. No backups were removed.');}
  }
  function editing(root){
    return document.querySelector('dialog[open]') || (root.contains(document.activeElement) && document.activeElement.matches('input,select,summary'));
  }
  async function refresh(){
    var root=manager();
    if(!root || editing(root)) return false;
    var url=managerURL();
    var response=await window.fetch(url.href,{credentials:'same-origin',cache:'no-store',headers:{Accept:'text/html'}});
    if(!response.ok)throw new Error('Unable to refresh backups.');
    var parsed=new DOMParser().parseFromString(await response.text(),'text/html'),next=parsed.querySelector('[data-np-backup-manager]');
    if(!root.isConnected || new URL(window.location.href).pathname!==url.pathname || editing(root))return false;
    if(!next)throw new Error('Sign in again to check backup progress.');
    // Preserve changes made while the list request was in flight.
    var searchEl=root.querySelector('[data-np-backup-search]'),domainEl=root.querySelector('[data-np-backup-domain]');
    var query=searchEl?searchEl.value:'',domain=domainEl?domainEl.value:'';
    var selected=Array.from(root.querySelectorAll('[data-np-backup-check]:checked')).map(function(b){return b.value;});
    ui.lifecycle.unmount(root);
    root.replaceWith(next);
    ui.lifecycle.mount(next);
    var oldDialog=document.getElementById('np-backup-create-dialog'),nextDialog=parsed.querySelector('#np-backup-create-dialog');
    if(oldDialog&&nextDialog){
      ui.lifecycle.unmount(oldDialog);
      oldDialog.replaceWith(nextDialog);
      ui.lifecycle.mount(nextDialog);
    }
    var nextSearch=next.querySelector('[data-np-backup-search]'),nextDomain=next.querySelector('[data-np-backup-domain]');
    if(nextSearch)nextSearch.value=query;if(nextDomain)nextDomain.value=domain;
    next.querySelectorAll('[data-np-backup-check]').forEach(function(b){b.checked=selected.includes(b.value)&&!b.disabled;});filter();
    var currentTab=document.querySelector('.np-subscription-head .np-tabs a.is-active'),newTab=parsed.querySelector('.np-subscription-head .np-tabs a.is-active');if(currentTab&&newTab)currentTab.replaceWith(newTab);
    return true;
  }
  function restores(){return document.querySelector('[data-np-restores]');}
  function restoring(){var node=restores();return !!(node&&node.hasAttribute('data-np-restores-pending'));}
  // Pages without the backup manager refresh only their restore progress.
  async function refreshRestores(){
    var current=restores();if(!current)return;
    var path=window.location.pathname,response=await window.fetch(window.location.href,{credentials:'same-origin',cache:'no-store',headers:{Accept:'text/html'}});
    if(!response.ok)throw new Error('Unable to refresh the restore.');
    var next=new DOMParser().parseFromString(await response.text(),'text/html').querySelector('[data-np-restores]');
    if(next&&current.isConnected&&window.location.pathname===path&&!document.querySelector('dialog[open]'))current.replaceWith(next);
  }
  async function poll(){
    clearTimeout(timer);var root=manager();if(!watching)return;
    if(!root){
      if(!restores())return;
      if(!document.hidden&&!document.querySelector('dialog[open]')){try{await refreshRestores();}catch(_){/* Try again on the next round. */}}
      // A large restore can take an hour, so later checks come less often.
      watching=restoring();if(watching)timer=setTimeout(poll,Date.now()-started>300000?30000:3000);
      return;
    }
    if(!document.hidden&&!document.querySelector('dialog[open]')){
      try{var updated=await refresh();root=manager();if(!root)return;if(updated&&!restoring()&&!root.querySelector('[data-backup-status="pending"],[data-backup-status="deleting"]')){watching=false;announce('Backup list updated. Check the status of your recovery points.');return;}}catch(error){watching=false;announce(error.message);return;}
    }
    timer=setTimeout(poll,Date.now()-started>300000?30000:3000);
  }
  function start(){clearTimeout(timer);filter();var root=manager();watching=restoring()||!!(root&&root.querySelector('[data-backup-status="pending"],[data-backup-status="deleting"]'));if(watching){started=Date.now();timer=setTimeout(poll,1500);}}
  document.addEventListener('input',function(e){if(e.target.matches('[data-np-backup-search]'))filter();});
  document.addEventListener('change',function(e){
    if(e.target.matches('[data-np-backup-select-all]')){var root=manager();if(root)root.querySelectorAll('[data-np-backup-row]:not([hidden]) [data-np-backup-check]:not(:disabled)').forEach(function(b){b.checked=e.target.checked;});}
    if(e.target.matches('[data-np-backup-select-all],[data-np-backup-check],[data-np-backup-domain]'))filter();
  });
  document.addEventListener('click',function(e){
    var link=e.target.closest('[data-np-backup-remove]');if(link&&!e.ctrlKey&&!e.metaKey){e.preventDefault();preview(link.href,link);}
    var cancel=e.target.closest('[data-np-backup-cancel]');if(cancel&&cancel.closest('dialog')){e.preventDefault();ui.dialogs.close(cancel.closest('dialog'));}
  });
  document.addEventListener('submit',async function(e){
    if(e.defaultPrevented)return;
    var form=e.target;
    if(form.matches('[data-np-backup-selection]')){e.preventDefault();var url=new URL(form.action);new FormData(form).forEach(function(v,k){url.searchParams.append(k,v);});if(url.searchParams.has('backup_id'))preview(url.href,form.querySelector('button'));return;}
    if(!form.matches('[data-np-backup-remove-form],[data-np-backup-create-form]'))return;
    e.preventDefault();if(form.dataset.busy==='true')return;var owner=manager();form.dataset.busy='true';ui.setBusy(form,true);
    try{
      var submitted=new URLSearchParams(new FormData(form)),removing=form.matches('[data-np-backup-remove-form]');
      var result=await request(form.action,{method:'POST',body:submitted});if(owner&&!owner.isConnected)return;
      var parent=form.closest('dialog');if(parent)ui.dialogs.close(parent);
      if(!manager()){window.location.assign(result.redirect);return;}
      // The mutation was accepted. A later read failure must be visible
      // outside the closed dialog and must never prompt a duplicate request.
      var updated=false;
      try {updated=await refresh();} catch (_) { /* Keep the existing list. */ }
      if(!updated){
        if(owner&&owner.isConnected)announce('Request accepted. Refresh the backup list to check progress before trying again.');
        return;
      }
      start();var states={};manager().querySelectorAll('[data-np-backup-row]').forEach(function(row){states[row.dataset.backupId]=row.dataset.backupStatus;});
      announce(backupOperationMessage(removing,states,removing?submitted.getAll('backup_id'):[String(result.backup_id)]));
    }catch(error){showError(form,error.message||'The request may have been accepted. Close this dialog and refresh the backup list before retrying.');if(!error.status||error.status>=500){form.dataset.uncertain='true';return;}}finally{if(!form.dataset.uncertain){form.dataset.busy='false';ui.setBusy(form,false);}}
  });
  document.addEventListener('nakpanel:navigated',start);
  document.addEventListener('visibilitychange',function(){if(!document.hidden&&watching)poll();});
  start();
}());
