param([string]$Base = 'http://localhost:8080')
$ErrorActionPreference = 'Stop'
Invoke-WebRequest -UseBasicParsing "$Base/" -SessionVariable customer | Out-Null
$menu = Invoke-RestMethod "$Base/api/menu"
if ($menu.Count -lt 1) { throw 'No menu data' }

$order = Invoke-RestMethod -Method Post -Uri "$Base/api/orders" -WebSession $customer -ContentType 'application/json' -Body ('{"items":[{"id":'+$menu[0].id+',"quantity":2}],"pickup_name":"Demo Customer","pickup_at":""}')
if ($order.status -ne 'PAID' -or $order.total -ne (2 * $menu[0].price)) { throw 'Expected approved order at the live menu price. Set payment success rate to 1.' }
if ($order.pickup_name -ne 'Demo Customer' -or $order.pickup_at -ne '') { throw 'Pickup details did not round-trip' }
$history = Invoke-RestMethod "$Base/api/orders" -WebSession $customer
if ($order.id -notin $history.id) { throw 'Order missing from customer history' }

Invoke-WebRequest -UseBasicParsing "$Base/" -SessionVariable otherCustomer | Out-Null
$otherHistory = Invoke-RestMethod "$Base/api/orders" -WebSession $otherCustomer
if ($order.id -in $otherHistory.id) { throw 'Order leaked across sessions' }

try {
  Invoke-RestMethod "$Base/api/staff/orders" | Out-Null
  throw 'Unauthorised staff request succeeded'
} catch {
  if ($null -eq $_.Exception.Response -or [int]$_.Exception.Response.StatusCode -ne 401) { throw }
}
'PASS: menu, live pricing, simulated payment, session isolation and staff access control.'
