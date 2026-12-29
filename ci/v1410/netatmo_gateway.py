import pathlib,os,re
root=pathlib.Path.cwd(); assert root==pathlib.Path(os.environ['TP819_LAB_DIR']) and os.getuid()==0
p=root/'niginx.conf';s=p.read_text();marker='        location /api {'
assert s.count(marker)==1
s=s.replace(marker,'''        location = /api/v1/plugin/netatmo { access_log off; return 404; }
        location ^~ /api/v1/plugin/netatmo/ { access_log off; return 404; }
        location ^~ /api/v1/service/access/netatmo/ {
            access_log off;
            error_log /dev/null crit;
            client_max_body_size 8k;
            proxy_cache off;
            proxy_pass http://backend:9999;
            proxy_set_header Host $http_host;
            proxy_set_header Origin $http_origin;
            proxy_set_header Sec-Fetch-Site $http_sec_fetch_site;
            proxy_set_header X-Token $http_x_token;
            proxy_hide_header Cache-Control;
            proxy_hide_header Referrer-Policy;
            add_header Cache-Control "no-store" always;
            add_header Referrer-Policy "no-referrer" always;
        }
        location = /service-access/netatmo-return {
            access_log off;
            error_log /dev/null crit;
            add_header Cache-Control "no-store" always;
            add_header Referrer-Policy "no-referrer" always;
            try_files /index.html =404;
        }
'''+marker,1)
p.write_text(s)
