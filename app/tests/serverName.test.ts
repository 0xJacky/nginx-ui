import type { NgxServer } from '../src/api/ngx'
import { describe, expect, test } from 'bun:test'
import {
  addServerNames,
  findRecordName,
  findServerNameDirectives,
  missingServerNames,
  serverNamesInText,
  serverNamesOf,
} from '../src/utils/serverName'

describe('missing server names', () => {
  test.each([
    ['www.example.com', 'www.example.com'],
    ['WWW.Example.com', 'www.example.com'],
    ['例子.example.com', 'xn--fsqu00a.example.com'],
    ['xn--fsqu00a.example.com', '例子.example.com'],
    ['*.example.com', 'www.example.com'],
    ['*.example.com', '*.example.com'],
    ['*.例子.com', 'www.xn--fsqu00a.com'],
    ['.example.com', 'example.com'],
    ['.example.com', 'www.example.com'],
    ['www.example.*', 'www.example.com'],
    ['~^(?<sub>.+)\\.example\\.com$', 'www.example.com'],
    ['~(?i)^WWW\\.example\\.com$', 'www.example.com'],
    ['~^(?P<sub>.+)\\.example\\.com$', 'www.example.com'],
  ])('%s covers %s', (present, name) => {
    expect(missingServerNames([present], [name])).toEqual([])
  })

  test.each([
    ['_', 'www.example.com'],
    ['*.example.com', 'example.com'],
    ['*.example.com', 'www.notexample.com'],
    ['www.example.com', '*.example.com'],
    ['www.example.*', 'api.example.com'],
    ['~^api\\d+\\.example\\.com$', 'www.example.com'],
    ['~^(unclosed', 'www.example.com'],
  ])('%s does not cover %s', (present, name) => {
    expect(missingServerNames([present], [name])).toEqual([name])
  })

  test('names of several records are added once', () => {
    expect(missingServerNames([], ['www.example.com', 'www.example.com'])).toEqual(['www.example.com'])
  })
})

test('new names go behind the ones that are there', () => {
  const directive = { directive: 'server_name', params: '_  "~^a{2}$" 例子.com' }
  addServerNames(directive, ['www.example.com', 'api.example.com'])
  expect(directive.params).toBe('_  "~^a{2}$" 例子.com www.example.com api.example.com')

  const typed = { directive: 'server_name', params: 'example.com;' }
  addServerNames(typed, ['www.example.com'])
  expect(typed.params).toBe('example.com www.example.com')

  const empty = { directive: 'server_name', params: '' }
  addServerNames(empty, ['www.example.com'])
  expect(empty.params).toBe('www.example.com')
})

test('reads every server_name of the structured configuration', () => {
  const servers: NgxServer[] = [
    {},
    {
      directives: [
        { directive: 'listen', params: '80' },
        { directive: 'server_name', params: 'a.com  "~^b{2}$"' },
      ],
    },
    {
      directives: [
        { directive: 'server_name', params: 'c.com' },
        { directive: 'server_name', params: 'd.com' },
      ],
    },
  ]
  expect(serverNamesOf(findServerNameDirectives(servers))).toEqual(['a.com', '~^b{2}$', 'c.com', 'd.com'])
  expect(serverNamesOf([
    { directive: 'server_name', params: 'a.com;' },
  ])).toEqual(['a.com'])
  expect(findServerNameDirectives(undefined)).toEqual([])
})

test('reads every server_name of the configuration text', () => {
  expect(serverNamesInText(`
# server_name commented.com;
server {
  server_name a.com # server_name comment.com;
    b.com
    "~^c{2};$" ~^d#e$;
  server_name_in_redirect off;
  proxy_ssl_server_name on;
  proxy_ssl_name $server_name;
}
server{server_name f.com;listen 80;}
`)).toEqual([
    'a.com',
    'b.com',
    '~^c{2};$',
    '~^d#e$',
    'f.com',
  ])
  expect(serverNamesInText('server { listen 80; }')).toEqual([])
})

test.each([
  [
    ['www.example.com'],
    'example.com',
    'www',
  ],
  [
    ['example.com'],
    'example.com',
    '@',
  ],
  [
    ['.example.com'],
    'example.com',
    '@',
  ],
  [
    ['*.example.com'],
    'example.com',
    '*',
  ],
  [
    ['a.b.Example.com.'],
    'example.com',
    'a.b',
  ],
  [
    ['www.例子.com'],
    'xn--fsqu00a.com',
    'www',
  ],
  [
    [
      'example.org',
      '_',
      '~^x\\.example\\.com$',
      'api.example.com',
    ],
    'example.com',
    'api',
  ],
  [
    [
      'www.example.org',
      'notexample.com',
      'com',
      'example.*',
    ],
    'example.com',
    undefined,
  ],
  [[], 'example.com', undefined],
])('record name for %j in %s is %s', (names, domain, expected) => {
  expect(findRecordName(names, domain)).toBe(expected)
})
