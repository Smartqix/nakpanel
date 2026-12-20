<?php
// WHMCS provisioning module. Place in modules/servers/nakpanel/nakpanel.php.
if (!defined('WHMCS')) { exit; }

function nakpanel_MetaData() {
    return ['DisplayName' => 'Nakpanel', 'APIVersion' => '1.1', 'RequiresServer' => true,
            'DefaultSSLPort' => '7443'];
}

function nakpanel_ConfigOptions() {
    return [
        'Plan slug' => ['Type' => 'text', 'Size' => '36'],
        'Provider' => ['Type' => 'text', 'Default' => 'admin', 'Description' => 'admin or reseller:ID'],
        'Installation ID' => ['Type' => 'text', 'Description' => 'Unique permanent label for this WHMCS instance'],
    ];
}

function nakpanel_request($params, $method, $path, $body = null) {
    $host = trim($params['serverhostname'] ?? '');
    $port = (int) (($params['serverport'] ?? 0) ?: 7443);
    $key = trim($params['serveraccesshash'] ?? '');
    if (!filter_var($host, FILTER_VALIDATE_DOMAIN, FILTER_FLAG_HOSTNAME)
        || $port < 1 || $port > 65535 || !preg_match('/^[a-zA-Z0-9._-]+$/D', $key)) {
        throw new RuntimeException('Check the server hostname, port and access hash.');
    }
    $url = 'https://' . $host . ':' . $port . '/api/v1/' . $path;
    $ch = curl_init($url);
    $headers = ['Authorization: Bearer ' . $key, 'Accept: application/json'];
    if ($body !== null) {
        $headers[] = 'Content-Type: application/json';
        curl_setopt($ch, CURLOPT_POSTFIELDS, json_encode($body, JSON_THROW_ON_ERROR));
    }
    curl_setopt_array($ch, [
        CURLOPT_HTTPHEADER => $headers, CURLOPT_CUSTOMREQUEST => $method,
        CURLOPT_RETURNTRANSFER => true, CURLOPT_FOLLOWLOCATION => false,
        CURLOPT_SSL_VERIFYPEER => true, CURLOPT_SSL_VERIFYHOST => 2,
        CURLOPT_CONNECTTIMEOUT => 5, CURLOPT_TIMEOUT => 15,
    ]);
    $response = curl_exec($ch);
    $code = curl_getinfo($ch, CURLINFO_RESPONSE_CODE);
    if ($response === false) {
        throw new RuntimeException('Check Nakpanel HTTPS connectivity and certificate trust.');
    }
    $result = json_decode($response, true);
    if (!is_array($result) || $code < 200 || $code >= 300) {
        $reason = $result['error']['code'] ?? '';
        $reason = is_string($reason) && preg_match('/^[a-z_]{1,64}$/D', $reason) ? $reason : 'unexpected_response';
        throw new RuntimeException("Nakpanel HTTP $code ($reason). Check Activity before retrying.");
    }
    return $result;
}

function nakpanel_TestConnection($params) {
    try {
        if ((nakpanel_request($params, 'GET', 'ping')['health'] ?? '') !== 'ok') {
            throw new RuntimeException('Nakpanel did not report healthy status.');
        }
        return ['success' => true];
    } catch (RuntimeException $e) {
        return ['success' => false, 'error' => $e->getMessage()];
    }
}

function nakpanel_checkIdentity($account, $ref, $domain, $provider) {
    if (($account['external_ref'] ?? '') !== $ref || ($account['provider'] ?? '') !== $provider
        || strtolower($account['primary_domain'] ?? '') !== $domain || $domain === '') {
        throw new RuntimeException('Account mismatch. Verify the installation ID, service, provider and domain.');
    }
}

function nakpanel_perform($params, $action, $send = 'nakpanel_request') {
    try {
        [$ref, $domain, $provider] = nakpanel_identity($params);
        $plan = trim($params['configoption1'] ?? '');
        $path = 'accounts/' . $ref;
        $desired = ['create' => 'active', 'suspend' => 'suspended', 'unsuspend' => 'active',
                    'cancel' => 'cancelled', 'change-plan' => 'active'];
        if (!isset($desired[$action])) { return 'Unsupported provisioning action.'; }
        if ($action === 'create') {
            $account = $send($params, 'POST', 'accounts', [
                'external_ref' => $ref, 'provider' => $provider, 'plan' => $plan,
                'email' => $params['clientsdetails']['email'] ?? '', 'domain' => $domain,
            ]);
        } else {
            $account = $send($params, 'GET', $path);
            nakpanel_checkIdentity($account, $ref, $domain, $provider);
            if ($action === 'cancel') {
                if (($account['status'] ?? '') !== 'cancelled') {
                    $account = $send($params, 'DELETE', $path);
                }
            } elseif ($action === 'change-plan') {
                $account = $send($params, 'POST', $path . '/change-plan', ['plan' => $plan]);
            } else {
                $account = $send($params, 'POST', $path . '/' . $action);
            }
        }
        nakpanel_checkIdentity($account, $ref, $domain, $provider);
        for ($i = 0; $i < 5 && ($account['status'] ?? '') === 'pending'; $i++) {
            sleep(2);
            $account = $send($params, 'GET', $path);
            nakpanel_checkIdentity($account, $ref, $domain, $provider);
        }
        if (in_array($action, ['create','change-plan'], true) && ($account['plan']['slug'] ?? '') !== $plan) {
            return 'Plan mismatch. Verify the plan slug and account in Nakpanel.';
        }
        if (($account['status'] ?? '') !== $desired[$action]) {
            return 'Requested state unconfirmed. Review the Nakpanel task before retrying.';
        }
        return 'success';
    } catch (RuntimeException $e) {
        return $e->getMessage();
    }
}
function nakpanel_CreateAccount($p) { return nakpanel_perform($p, 'create'); }
function nakpanel_SuspendAccount($p) { return nakpanel_perform($p, 'suspend'); }
function nakpanel_UnsuspendAccount($p) { return nakpanel_perform($p, 'unsuspend'); }
function nakpanel_ChangePackage($p) { return nakpanel_perform($p, 'change-plan'); }
function nakpanel_TerminateAccount($p) { return nakpanel_perform($p, 'cancel'); }

function nakpanel_identity($params) {
    $installation = trim($params['configoption3'] ?? '');
    $service = (string) ($params['serviceid'] ?? '');
    $provider = trim($params['configoption2'] ?? 'admin');
    $domain = strtolower(trim($params['domain'] ?? ''));
    if (!preg_match('/^[a-z0-9][a-z0-9-]{0,39}$/D', $installation)
        || !preg_match('/^[1-9][0-9]*$/D', $service) || $domain === '') {
        throw new RuntimeException('Configure the permanent installation ID, service ID and domain.');
    }
    return ['whmcs-' . $installation . '-' . $service, $domain, $provider];
}

function nakpanel_usageFields($params, $send = 'nakpanel_request') {
    try {
        [$ref, $domain, $provider] = nakpanel_identity($params);
        $usage = $send($params, 'GET', 'accounts/' . $ref . '/usage');
        nakpanel_checkIdentity($usage, $ref, $domain, $provider);
        $at = strtotime($usage['collected_at'] ?? '');
        if ($at === false || $at > time() + 30 || $at < time() - 1800) {
            throw new RuntimeException('Invalid sample time.');
        }
        $fields = ['Nakpanel usage' => gmdate('Y-m-d H:i', $at) . ' UTC'];
        foreach (['disk' => 'Disk', 'bandwidth' => 'Bandwidth'] as $key => $label) {
            $bytes = $usage[$key . '_bytes'] ?? null;
            $limit = $usage[$key . '_limit_mb'] ?? null;
            if (!is_int($bytes) || $bytes < 0 || !is_int($limit) || $limit < 0) {
                throw new RuntimeException('Invalid usage data.');
            }
            $fields[$label] = number_format($bytes / 1048576, 2) . ' MiB / ' .
                ($limit === 0 ? 'unlimited' : number_format($limit) . ' MiB');
        }
        return $fields;
    } catch (Throwable $e) {
        return ['Nakpanel usage' => 'Unavailable. Check the enrolling key, service identity and latest usage collection.'];
    }
}

function nakpanel_AdminServicesTabFields($params) {
    return nakpanel_usageFields($params);
}
