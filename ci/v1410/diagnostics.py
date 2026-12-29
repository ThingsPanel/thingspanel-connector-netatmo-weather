import pathlib,re,sys
for line in pathlib.Path(sys.argv[1]).read_text(errors='replace').splitlines():
 m=re.fullmatch(r"RuntimeError: (GET|POST|PUT) /api/v[12]/[a-zA-Z0-9_/-]+: (HTTP [0-9]{3}, code (?:None|[A-Z0-9_]+)|returned code [A-Z0-9_]+)",line)
 if m:print('API error:',m.group(1),m.group(2))
 elif re.fullmatch(r"(?:AssertionError|KeyError|ValueError|TypeError|AttributeError|IndexError)(?::.*)?",line):print("Fixture error:",line.split(':',1)[0])
 elif line in ('Local super-admin login OK','Existing lab tenant login OK','Created local dedicated test tenant; login OK','Created local lab-only super admin via official init endpoint'):print(line)

 # Only file basename, line number and function from our fixture, never args or locals.
 m=re.fullmatch(r'  File "[^"\n]*/ci/v1410/([a-z_]+\.py)", line ([0-9]+), in ([a-zA-Z0-9_<>]+)',line)
 if m: print('Fixture location:', *m.groups())
 elif re.fullmatch(r'[a-zA-Z_][a-zA-Z0-9_.]*(?:Error|Exception)(?::.*)?',line):
  print('Exception class:',line.split(':',1)[0])
