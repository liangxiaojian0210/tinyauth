# Shared auth_request block.
# Include this file in every protected business location:
#   include /etc/nginx/conf.d/tinyauth-auth.inc;

auth_request /_tinyauth;

auth_request_set $tinyauth_user     $upstream_http_remote_user;
auth_request_set $tinyauth_name     $upstream_http_remote_name;
auth_request_set $tinyauth_email    $upstream_http_remote_email;
auth_request_set $tinyauth_groups   $upstream_http_remote_groups;
auth_request_set $tinyauth_sub      $upstream_http_remote_sub;
auth_request_set $tinyauth_location $upstream_http_x_tinyauth_location;

proxy_set_header Remote-User   $tinyauth_user;
proxy_set_header Remote-Name   $tinyauth_name;
proxy_set_header Remote-Email  $tinyauth_email;
proxy_set_header Remote-Groups $tinyauth_groups;
proxy_set_header Remote-Sub    $tinyauth_sub;

proxy_set_header Host              $host;
proxy_set_header X-Real-IP         $remote_addr;
proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
proxy_set_header X-Forwarded-Proto $scheme;
