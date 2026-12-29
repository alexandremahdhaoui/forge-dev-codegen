// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package sampletool

const Schema = "Resource"

const Documents = `openapi: 3.0.3
info:
  title: Files that a test of the port kinds reads
  version: 1.0.0
paths: {}
components:
  schemas:
    Resource:
      description: One file of the test. The key kind picks the schema.
      oneOf:
        - $ref: "#/components/schemas/Profile"
        - $ref: "#/components/schemas/Resolver"
        - $ref: "#/components/schemas/Server"
      discriminator:
        propertyName: kind
    Head:
      type: object
      required:
        - kind
        - metadata
      properties:
        kind:
          type: string
        metadata:
          $ref: "#/components/schemas/Metadata"
    Metadata:
      type: object
      required:
        - name
      properties:
        name:
          type: string
          pattern: "^[a-z][a-z0-9-]*$"
        labels:
          type: object
          additionalProperties:
            type: string
    Profile:
      allOf:
        - $ref: "#/components/schemas/Head"
        - type: object
          required:
            - refs
          properties:
            refs:
              type: array
              items:
                $ref: "#/components/schemas/Metadata"
    Resolver:
      allOf:
        - $ref: "#/components/schemas/Head"
        - type: object
          required:
            - spec
          properties:
            spec:
              $ref: "#/components/schemas/ResolverSpec"
    ResolverSpec:
      oneOf:
        - $ref: "#/components/schemas/FmtResolver"
        - $ref: "#/components/schemas/PlainResolver"
      discriminator:
        propertyName: type
        mapping:
          fmt: "#/components/schemas/FmtResolver"
          plain: "#/components/schemas/PlainResolver"
    FmtResolver:
      type: object
      required:
        - type
        - template
      properties:
        type:
          type: string
        template:
          type: string
          minLength: 1
    PlainResolver:
      type: object
      required:
        - type
      properties:
        defines:
          type: string
          x-defines: alias
        follows:
          type: string
          x-refers: alias
        type:
          type: string
    Server:
      allOf:
        - $ref: "#/components/schemas/Head"
        - type: object
          properties:
            environment:
              type: object
              additionalProperties:
                type: string
            port:
              type: integer
            position:
              $ref: "#/components/schemas/Position"
            weight:
              type: number
            isPublic:
              type: boolean
            owner:
              description: Person who answers for the server
              nullable: true
              allOf:
                - $ref: "#/components/schemas/Metadata"
    Position:
      type: object
      required:
        - x
      properties:
        x:
          type: integer
        y:
          type: integer
`
