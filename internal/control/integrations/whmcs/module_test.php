<?php
define('WHMCS', true);
require __DIR__ . '/nakpanel.php';
$p = ['serviceid' => 42, 'domain' => 'shop.example', 'configoption1' => 'basic',
      'configoption2' => 'admin', 'configoption3' => 'demo', 'clientsdetails' => ['email'=>'qa@example.test']];
$account = ['external_ref'=>'whmcs-demo-42','provider'=>'admin','primary_domain'=>'shop.example','plan'=>['slug'=>'basic'],'status'=>'active'];
$paths = [];
$send = function ($params, $method, $path, $body=null) use ($account, &$paths) {
    $paths[] = "$method $path";
    if ($method === 'DELETE') { $account['status']='cancelled'; }
    if (str_ends_with($path,'/suspend')) { $account['status']='suspended'; }
    if ($path === 'accounts' && ($body['external_ref'] !== $account['external_ref'] || $body['email'] !== 'qa@example.test')) {
        throw new Exception('wrong payload');
    }
    return $account;
};
foreach (['create','suspend','unsuspend','change-plan','cancel'] as $op) {
    if (nakpanel_perform($p,$op,$send) !== 'success') {throw new Exception($op);}
}
if (end($paths) !== 'DELETE accounts/whmcs-demo-42') {throw new Exception('unsafe cancellation');}
$p['domain']='other.example';
$count=count($paths);
if (nakpanel_perform($p,'cancel',$send)==='success'|| count($paths)!==$count+1) {throw new Exception('wrong account');}
$p['domain']='shop.example';
if (nakpanel_perform($p,'create',fn()=>array_merge($account,['status'=>'failed']))==='success') {throw new Exception('false success');}
echo "WHMCS lifecycle and failure handling passed\n";
